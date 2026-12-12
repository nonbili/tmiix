package com.wails.app;

import android.content.Context;
import android.content.SharedPreferences;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyPermanentlyInvalidatedException;
import android.security.keystore.KeyProperties;
import android.util.Base64;
import android.util.Log;

import androidx.annotation.NonNull;
import androidx.annotation.RequiresApi;
import androidx.biometric.BiometricManager;
import androidx.biometric.BiometricPrompt;
import androidx.core.content.ContextCompat;
import androidx.fragment.app.FragmentActivity;

import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.security.UnrecoverableKeyException;
import java.util.Arrays;
import java.util.HashMap;
import java.util.Map;

import javax.crypto.AEADBadTagException;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/**
 * Stores SSH key passphrases, each encrypted with its own Android Keystore key.
 * The Keystore requires a strong biometric scan for every use of such a key and
 * never accepts the device PIN instead. It destroys the key when a fingerprint
 * or face is enrolled, so someone who knows the PIN cannot add theirs to get in.
 *
 * Called from key_vault_android.go. Passphrases go directly between the two,
 * never through the WebView.
 */
public final class KeyVault {
    private static final String TAG = "KeyVault";
    private static final String KEYSTORE = "AndroidKeyStore";
    private static final String CIPHER = "AES/GCM/NoPadding";

    // Keep in step with nativeResult in key_vault_android.go.
    private static final int OK = 0;
    private static final int CANCELLED = 1;
    private static final int INVALIDATED = 2;
    private static final int FAILED = 3;

    private static final Handler mainHandler = new Handler(Looper.getMainLooper());
    // Main thread only.
    private static final Map<Integer, BiometricPrompt> prompts = new HashMap<>();
    private static volatile FragmentActivity activity;

    private KeyVault() {}

    private static native void nativeAttach();
    private static native void nativeResult(int id, int status, byte[] value);

    /** Call after WailsBridge has loaded the native library. */
    static void attach(FragmentActivity current) {
        activity = current;
        prompts.clear();
        nativeAttach();
    }

    static void detach(FragmentActivity current) {
        if (activity == current) activity = null;
    }

    // Called from Go, on any thread.

    static boolean available() {
        Context context = activity;
        return context != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.N
                && BiometricManager.from(context).canAuthenticate(BiometricManager.Authenticators.BIOMETRIC_STRONG)
                == BiometricManager.BIOMETRIC_SUCCESS;
    }

    static boolean has(byte[] path) {
        Context context = activity;
        return context != null && prefs(context).contains(text(path));
    }

    static void remove(byte[] path) {
        Context context = activity;
        if (context == null) return;
        prefs(context).edit().remove(text(path)).commit();
        deleteKey(text(path));
    }

    static void cancel(int id) {
        mainHandler.post(() -> {
            BiometricPrompt prompt = prompts.get(id);
            if (prompt != null) prompt.cancelAuthentication();
        });
    }

    /** Saves secret for path, or loads the saved one if secret is null. */
    static void start(int id, byte[] path, byte[] secret) {
        mainHandler.post(() -> {
            try {
                FragmentActivity current = activity;
                // BiometricPrompt ignores the request without a callback then.
                if (current == null || current.getSupportFragmentManager().isStateSaved()) {
                    finish(id, CANCELLED, null, secret);
                } else if (Build.VERSION.SDK_INT < Build.VERSION_CODES.N) {
                    finish(id, FAILED, null, secret);
                } else {
                    show(current, id, text(path), secret);
                }
            } catch (KeyPermanentlyInvalidatedException | UnrecoverableKeyException e) {
                finish(id, INVALIDATED, null, secret);
            } catch (Exception e) {
                Log.e(TAG, "could not start", e);
                finish(id, FAILED, null, secret);
            }
        });
    }

    @RequiresApi(Build.VERSION_CODES.N)
    private static void show(FragmentActivity current, int id, String path, byte[] secret) throws Exception {
        SharedPreferences prefs = prefs(current);
        Cipher cipher = Cipher.getInstance(CIPHER);
        byte[] saved = null;
        if (secret != null) {
            cipher.init(Cipher.ENCRYPT_MODE, createKey(path));
        } else {
            String[] parts = prefs.getString(path, "").split(":");
            SecretKey key = (SecretKey) keyStore().getKey(alias(path), null);
            if (key == null || parts.length != 2) {
                finish(id, INVALIDATED, null, null);
                return;
            }
            cipher.init(Cipher.DECRYPT_MODE, key,
                    new GCMParameterSpec(128, Base64.decode(parts[0], Base64.NO_WRAP)));
            saved = Base64.decode(parts[1], Base64.NO_WRAP);
        }

        final byte[] encrypted = saved;
        BiometricPrompt prompt = new BiometricPrompt(current, ContextCompat.getMainExecutor(current),
                new BiometricPrompt.AuthenticationCallback() {
                    @Override
                    public void onAuthenticationSucceeded(@NonNull BiometricPrompt.AuthenticationResult result) {
                        try {
                            Cipher unlocked = result.getCryptoObject().getCipher();
                            if (secret == null) {
                                finish(id, OK, unlocked.doFinal(encrypted), null);
                                return;
                            }
                            String value = Base64.encodeToString(unlocked.getIV(), Base64.NO_WRAP) + ":"
                                    + Base64.encodeToString(unlocked.doFinal(secret), Base64.NO_WRAP);
                            boolean ok = prefs.edit().putString(path, value).commit();
                            finish(id, ok ? OK : FAILED, null, secret);
                        } catch (AEADBadTagException e) {
                            finish(id, INVALIDATED, null, secret);
                        } catch (Exception e) {
                            Log.e(TAG, "could not use the key", e);
                            finish(id, FAILED, null, secret);
                        }
                    }

                    @Override
                    public void onAuthenticationError(int code, @NonNull CharSequence message) {
                        if (secret != null) deleteKey(path);
                        boolean cancelled = code == BiometricPrompt.ERROR_USER_CANCELED
                                || code == BiometricPrompt.ERROR_CANCELED
                                // The button declines saving, but asks to type when loading.
                                || (secret != null && code == BiometricPrompt.ERROR_NEGATIVE_BUTTON);
                        finish(id, cancelled ? CANCELLED : FAILED, null, secret);
                    }
                });
        prompts.put(id, prompt);
        String name = path.substring(path.lastIndexOf('/') + 1);
        prompt.authenticate(new BiometricPrompt.PromptInfo.Builder()
                .setTitle(secret == null ? "Unlock SSH key" : "Use biometrics for this SSH key")
                .setSubtitle(name)
                .setNegativeButtonText(secret == null ? "Use passphrase" : "Not now")
                .setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG)
                .setConfirmationRequired(false)
                .build(), new BiometricPrompt.CryptoObject(cipher));
    }

    private static void finish(int id, int status, byte[] value, byte[] secret) {
        prompts.remove(id);
        nativeResult(id, status, value);
        if (value != null) Arrays.fill(value, (byte) 0);
        if (secret != null) Arrays.fill(secret, (byte) 0);
    }

    @RequiresApi(Build.VERSION_CODES.N)
    private static SecretKey createKey(String path) throws Exception {
        KeyGenParameterSpec.Builder spec = new KeyGenParameterSpec.Builder(alias(path),
                KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .setUserAuthenticationRequired(true)
                .setInvalidatedByBiometricEnrollment(true);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            spec.setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG);
        }
        KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE);
        generator.init(spec.build());
        return generator.generateKey();
    }

    private static void deleteKey(String path) {
        try {
            keyStore().deleteEntry(alias(path));
        } catch (Exception e) {
            Log.e(TAG, "could not delete the key", e);
        }
    }

    private static KeyStore keyStore() throws Exception {
        KeyStore store = KeyStore.getInstance(KEYSTORE);
        store.load(null);
        return store;
    }

    private static String alias(String path) {
        return "ssh-passphrase:" + path;
    }

    private static SharedPreferences prefs(Context context) {
        return context.getSharedPreferences("key_vault", Context.MODE_PRIVATE);
    }

    private static String text(byte[] value) {
        return new String(value, StandardCharsets.UTF_8);
    }
}
