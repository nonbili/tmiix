//go:build android && cgo

package main

/*
#include <jni.h>
#include <stdlib.h>

static JavaVM *vaultVM;
static jclass vaultClass;

static void vaultAttach(JNIEnv *env, jclass cls) {
	if (vaultClass != NULL) return;
	(*env)->GetJavaVM(env, &vaultVM);
	vaultClass = (*env)->NewGlobalRef(env, cls);
}

static JNIEnv *vaultEnter(int *attached) {
	JNIEnv *env = NULL;
	*attached = 0;
	if (vaultVM == NULL) return NULL;
	if ((*vaultVM)->GetEnv(vaultVM, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
		if ((*vaultVM)->AttachCurrentThread(vaultVM, &env, NULL) != JNI_OK) return NULL;
		*attached = 1;
	}
	if ((*env)->PushLocalFrame(env, 8) != 0) {
		(*env)->ExceptionClear(env);
		if (*attached) (*vaultVM)->DetachCurrentThread(vaultVM);
		return NULL;
	}
	return env;
}

static int vaultLeave(JNIEnv *env, int attached) {
	int failed = (*env)->ExceptionCheck(env);
	if (failed) {
		(*env)->ExceptionDescribe(env);
		(*env)->ExceptionClear(env);
	}
	(*env)->PopLocalFrame(env, NULL);
	if (attached) (*vaultVM)->DetachCurrentThread(vaultVM);
	return !failed;
}

static jbyteArray vaultBytes(JNIEnv *env, const void *data, int len) {
	jbyteArray array = (*env)->NewByteArray(env, len);
	if (array != NULL) (*env)->SetByteArrayRegion(env, array, 0, len, data);
	return array;
}

static int vaultAvailable(void) {
	int attached, ok = 0;
	JNIEnv *env = vaultEnter(&attached);
	if (env == NULL) return 0;
	jmethodID method = (*env)->GetStaticMethodID(env, vaultClass, "available", "()Z");
	if (method != NULL) ok = (*env)->CallStaticBooleanMethod(env, vaultClass, method);
	return vaultLeave(env, attached) && ok;
}

static int vaultHas(const void *path, int pathLen) {
	int attached, ok = 0;
	JNIEnv *env = vaultEnter(&attached);
	if (env == NULL) return 0;
	jmethodID method = (*env)->GetStaticMethodID(env, vaultClass, "has", "([B)Z");
	jbyteArray jpath = method == NULL ? NULL : vaultBytes(env, path, pathLen);
	if (jpath != NULL) ok = (*env)->CallStaticBooleanMethod(env, vaultClass, method, jpath);
	return vaultLeave(env, attached) && ok;
}

static void vaultRemove(const void *path, int pathLen) {
	int attached;
	JNIEnv *env = vaultEnter(&attached);
	if (env == NULL) return;
	jmethodID method = (*env)->GetStaticMethodID(env, vaultClass, "remove", "([B)V");
	jbyteArray jpath = method == NULL ? NULL : vaultBytes(env, path, pathLen);
	if (jpath != NULL) (*env)->CallStaticVoidMethod(env, vaultClass, method, jpath);
	vaultLeave(env, attached);
}

// A NULL secret loads the saved one.
static int vaultStart(int id, const void *path, int pathLen, const void *secret, int secretLen) {
	int attached, started = 0;
	JNIEnv *env = vaultEnter(&attached);
	if (env == NULL) return 0;
	jmethodID method = (*env)->GetStaticMethodID(env, vaultClass, "start", "(I[B[B)V");
	jbyteArray jpath = method == NULL ? NULL : vaultBytes(env, path, pathLen);
	jbyteArray jsecret = jpath == NULL || secret == NULL ? NULL : vaultBytes(env, secret, secretLen);
	if (jpath != NULL && (secret == NULL || jsecret != NULL)) {
		(*env)->CallStaticVoidMethod(env, vaultClass, method, (jint)id, jpath, jsecret);
		started = 1;
	}
	return vaultLeave(env, attached) && started;
}

static void vaultCancel(int id) {
	int attached;
	JNIEnv *env = vaultEnter(&attached);
	if (env == NULL) return;
	jmethodID method = (*env)->GetStaticMethodID(env, vaultClass, "cancel", "(I)V");
	if (method != NULL) (*env)->CallStaticVoidMethod(env, vaultClass, method, (jint)id);
	vaultLeave(env, attached);
}

static int vaultArrayLength(JNIEnv *env, jbyteArray array) {
	return array == NULL ? 0 : (*env)->GetArrayLength(env, array);
}

static void vaultCopyArray(JNIEnv *env, jbyteArray array, void *to, int len) {
	(*env)->GetByteArrayRegion(env, array, 0, len, to);
}
*/
import "C"

import (
	"context"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

// androidKeyVault calls KeyVault.java.
type androidKeyVault struct {
	// turn holds one token: Android shows one biometric prompt at a time.
	turn chan struct{}

	mu      sync.Mutex
	nextID  int
	pending map[int]chan vaultResult
}

type vaultResult struct {
	value string
	err   error
}

var androidVault = &androidKeyVault{turn: make(chan struct{}, 1), pending: map[int]chan vaultResult{}}

func newKeyVault() keyVault { return androidVault }

func (v *androidKeyVault) available() bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return C.vaultAvailable() != 0
}

func (v *androidKeyVault) has(path string) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return C.vaultHas(unsafe.Pointer(unsafe.StringData(path)), C.int(len(path))) != 0
}

func (v *androidKeyVault) remove(path string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	C.vaultRemove(unsafe.Pointer(unsafe.StringData(path)), C.int(len(path)))
}

func (v *androidKeyVault) store(ctx context.Context, path, passphrase string) error {
	_, err := v.prompt(ctx, path, []byte(passphrase))
	return err
}

func (v *androidKeyVault) load(ctx context.Context, path string) (string, error) {
	return v.prompt(ctx, path, nil)
}

func (v *androidKeyVault) prompt(ctx context.Context, path string, secret []byte) (string, error) {
	select {
	case v.turn <- struct{}{}:
		defer func() { <-v.turn }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	result := make(chan vaultResult, 1)
	v.mu.Lock()
	v.nextID++
	id := v.nextID
	v.pending[id] = result
	v.mu.Unlock()

	if !v.start(id, path, secret) {
		v.finish(id, vaultResult{err: errVaultFailed})
	}
	select {
	case got := <-result:
		return got.value, got.err
	case <-ctx.Done():
		C.vaultCancel(C.int(id))
		// Let the prompt close before the next one may open.
		select {
		case <-result:
		case <-time.After(2 * time.Second):
			v.finish(id, vaultResult{})
		}
		return "", ctx.Err()
	}
}

func (v *androidKeyVault) start(id int, path string, secret []byte) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return C.vaultStart(C.int(id), unsafe.Pointer(unsafe.StringData(path)), C.int(len(path)),
		unsafe.Pointer(unsafe.SliceData(secret)), C.int(len(secret))) != 0
}

func (v *androidKeyVault) finish(id int, result vaultResult) {
	v.mu.Lock()
	reply := v.pending[id]
	delete(v.pending, id)
	v.mu.Unlock()
	if reply != nil {
		reply <- result
	}
}

// nativeAttach runs for each new activity. A prompt of the previous one will
// never answer.
//
//export Java_com_wails_app_KeyVault_nativeAttach
func Java_com_wails_app_KeyVault_nativeAttach(env *C.JNIEnv, class C.jclass) {
	C.vaultAttach(env, class)
	androidVault.mu.Lock()
	pending := androidVault.pending
	androidVault.pending = map[int]chan vaultResult{}
	androidVault.mu.Unlock()
	for _, reply := range pending {
		reply <- vaultResult{err: errVaultCancelled}
	}
}

//export Java_com_wails_app_KeyVault_nativeResult
func Java_com_wails_app_KeyVault_nativeResult(env *C.JNIEnv, _ C.jclass, id, status C.jint, value C.jbyteArray) {
	var result vaultResult
	// Keep in step with the constants in KeyVault.java.
	switch status {
	case 0:
		if n := C.vaultArrayLength(env, value); n > 0 {
			data := make([]byte, int(n))
			C.vaultCopyArray(env, value, unsafe.Pointer(&data[0]), n)
			result.value = string(data)
			clear(data)
		}
	case 1:
		result.err = errVaultCancelled
	case 2:
		result.err = errVaultInvalidated
	default:
		result.err = errVaultFailed
	}
	androidVault.finish(int(id), result)
}
