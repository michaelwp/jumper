package cli

import "testing"

func TestVersion(t *testing.T) {
	if currentVersion() == "" {
		t.Error("no version")
	}
	defer func(old string) { version = old }(version)
	version = "1.2.3"
	if v := currentVersion(); v != "1.2.3" {
		t.Errorf("got %s", v)
	}
	bodies := isolate(t)
	if _, err := run(t, "", "-version"); err != nil || len(*bodies) != 0 {
		t.Errorf("error %v, %d requests", err, len(*bodies))
	}
}
