package pkgs

import (
	"testing"
)

func TestSetDependency(t *testing.T) {
	src := "# My app\nname = \"Notes\"\n\n[dependencies]\n# charts\ncharts = \"https://github.com/acme/charts@v1.0.0\"\n\n[ios]\nteam = \"X\"\n"
	got := string(setDependency([]byte(src), "colors", "../colors"))
	want := "# My app\nname = \"Notes\"\n\n[dependencies]\n# charts\ncharts = \"https://github.com/acme/charts@v1.0.0\"\ncolors = \"../colors\"\n\n[ios]\nteam = \"X\"\n"
	if got != want {
		t.Fatalf("add:\n%s\nwant:\n%s", got, want)
	}
	got = string(setDependency([]byte(got), "charts", "https://github.com/acme/charts@v1.2.0"))
	if want2 := "charts = \"https://github.com/acme/charts@v1.2.0\""; !contains(got, want2) {
		t.Fatalf("replace:\n%s", got)
	}
	got = string(setDependency([]byte(got), "charts", ""))
	if contains(got, "charts =") {
		t.Fatalf("remove:\n%s", got)
	}
	got = string(setDependency([]byte("name = \"x\"\n"), "a", "1.0.0"))
	if got != "name = \"x\"\n\n[dependencies]\na = \"1.0.0\"\n" {
		t.Fatalf("new table:\n%q", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestReservedNames(t *testing.T) {
	for _, n := range []string{"std/charts", "platform/battery", "asuka/http", "@acme/charts", "ui-kit", "9lives", ""} {
		if CheckName(n) == nil {
			t.Errorf("%s: no error", n)
		}
	}
	for _, n := range []string{"charts", "ui_kit", "Charts2"} {
		if err := CheckName(n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
}
