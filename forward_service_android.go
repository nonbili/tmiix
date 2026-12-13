//go:build android && cgo

package main

/*
#include <jni.h>

static JavaVM *forwardVM;
static jclass forwardClass;

static void forwardAttach(JNIEnv *env, jclass cls) {
	if (forwardClass != NULL) return;
	(*env)->GetJavaVM(env, &forwardVM);
	forwardClass = (*env)->NewGlobalRef(env, cls);
}

static void forwardUpdate(int count, const void *text, int textLen) {
	JNIEnv *env = NULL;
	int attached = 0;
	if (forwardVM == NULL) return;
	if ((*forwardVM)->GetEnv(forwardVM, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
		if ((*forwardVM)->AttachCurrentThread(forwardVM, &env, NULL) != JNI_OK) return;
		attached = 1;
	}
	if ((*env)->PushLocalFrame(env, 4) == 0) {
		jmethodID method = (*env)->GetStaticMethodID(env, forwardClass, "update", "(I[B)V");
		jbyteArray jtext = method == NULL ? NULL : (*env)->NewByteArray(env, textLen);
		if (jtext != NULL) {
			(*env)->SetByteArrayRegion(env, jtext, 0, textLen, text);
			(*env)->CallStaticVoidMethod(env, forwardClass, method, (jint)count, jtext);
		}
		if ((*env)->ExceptionCheck(env)) {
			(*env)->ExceptionDescribe(env);
			(*env)->ExceptionClear(env);
		}
		(*env)->PopLocalFrame(env, NULL);
	} else {
		(*env)->ExceptionClear(env);
	}
	if (attached) (*forwardVM)->DetachCurrentThread(forwardVM);
}

static void forwardRequestNotifications(void) {
	JNIEnv *env = NULL;
	int attached = 0;
	if (forwardVM == NULL) return;
	if ((*forwardVM)->GetEnv(forwardVM, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
		if ((*forwardVM)->AttachCurrentThread(forwardVM, &env, NULL) != JNI_OK) return;
		attached = 1;
	}
	jmethodID method = (*env)->GetStaticMethodID(env, forwardClass, "requestNotificationPermission", "()V");
	if (method != NULL) (*env)->CallStaticVoidMethod(env, forwardClass, method);
	if ((*env)->ExceptionCheck(env)) {
		(*env)->ExceptionDescribe(env);
		(*env)->ExceptionClear(env);
	}
	if (attached) (*forwardVM)->DetachCurrentThread(forwardVM);
}
*/
import "C"

import (
	"runtime"
	"unsafe"
)

// keepForwardsAlive runs PortForwardService while count is above zero. Its
// notification shows text, and keeps Android from stopping the process while
// another app, such as an RDP client, is in front. Callers keep the updates in
// order.
func keepForwardsAlive(count int, text string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	data := []byte(text)
	if len(data) == 0 {
		data = []byte{' '}
	}
	C.forwardUpdate(C.int(count), unsafe.Pointer(&data[0]), C.int(len(data)))
}

// requestForwardNotifications asks for the permission to show the notification
// of PortForwardService, unless the app has it. Without it the service still
// runs, but shows only in the system's list of active apps.
func requestForwardNotifications() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	C.forwardRequestNotifications()
}

//export Java_com_wails_app_PortForwardService_nativeAttach
func Java_com_wails_app_PortForwardService_nativeAttach(env *C.JNIEnv, class C.jclass) {
	C.forwardAttach(env, class)
}
