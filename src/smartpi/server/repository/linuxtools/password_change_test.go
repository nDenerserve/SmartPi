package linuxtoolsRepository

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPasswordChangeForced(t *testing.T) {
	dir := t.TempDir()
	fixture := filepath.Join(dir, "shadow")
	content := "root:*:19000:0:99999:7:::\n" +
		"smartpi:$y$hash:0:0:99999:7:::\n" +
		"bob:$y$hash:20100:0:99999:7:::\n" +
		"empty:$y$hash::0:99999:7:::\n"
	if err := os.WriteFile(fixture, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	saved := shadowPath
	shadowPath = fixture
	defer func() { shadowPath = saved }()

	cases := map[string]bool{
		"smartpi": true,  // chage -d 0
		"bob":     false, // normal change date
		"empty":   false, // aging disabled
		"nobody":  false, // not in the file
		"smart":   false, // prefix of another name
	}
	for name, want := range cases {
		if got := passwordChangeForced(name); got != want {
			t.Errorf("passwordChangeForced(%q) = %v, want %v", name, got, want)
		}
	}

	shadowPath = filepath.Join(dir, "missing")
	if passwordChangeForced("smartpi") {
		t.Error("missing shadow file must not force a change")
	}
}
