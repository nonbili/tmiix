package main

import "testing"

func TestPortableIdentityFile(t *testing.T) {
	const (
		iosDir     = "/var/mobile/Containers/Data/Application/NEW-ID/Library/Application Support/ssh"
		oldIOSDir  = "/var/mobile/Containers/Data/Application/OLD-ID/Library/Application Support/ssh"
		androidDir = "/data/user/0/jp.nonbili.tmiix/files/ssh"
	)
	for _, test := range []struct{ name, path, dir, want string }{
		{"default", "", iosDir, ""},
		{"no key", "none", iosDir, "none"},
		{"name", "review", iosDir, "review"},
		{"current container", iosDir + "/review", iosDir, "review"},
		{"earlier container", oldIOSDir + "/review", iosDir, "review"},
		{"earlier container with /private", "/private" + oldIOSDir + "/review", iosDir, "review"},
		{"key named none", oldIOSDir + "/none", iosDir, iosDir + "/none"},
		{"elsewhere in the container", oldIOSDir + "/sub/review", iosDir, oldIOSDir + "/sub/review"},
		{"android", androidDir + "/review", androidDir, "review"},
		{"outside the app", "/sdcard/ssh/review", androidDir, "/sdcard/ssh/review"},
		{"home", "~/review", androidDir, "~/review"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := portableIdentityFile(test.path, test.dir); got != test.want {
				t.Fatalf("portableIdentityFile(%q) = %q, want %q", test.path, got, test.want)
			}
		})
	}
}
