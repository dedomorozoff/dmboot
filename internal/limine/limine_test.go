package limine

import "testing"

func TestConfigPathUsesConf(t *testing.T) {
	if got := ConfigPath("/x/limine.conf"); got != "/x/limine.conf" {
		t.Fatalf("conf path = %q", got)
	}
}

func TestConfigPathDefaultWhenNoFile(t *testing.T) {
	if got := ConfigPath("/x/limine.efi"); got != DefaultConf {
		t.Fatalf("default = %q, want %q", got, DefaultConf)
	}
}
