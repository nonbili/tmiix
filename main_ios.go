//go:build ios

package main

import "C"

// WailsIOSMain is called by the WailsAppDelegate, on a background thread, once
// UIKit has finished launching.
//
//export WailsIOSMain
func WailsIOSMain() {
	main()
}
