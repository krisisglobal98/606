package route

import "testing"

func TestDatabaseName(t *testing.T) {
	for alias, want := range map[string]string{"SAM": "dor_apims_sam", " Ams ": "dor_apims_ams", "PISP2": "dor_apims_pisp2", "": "", "a;b": "", "x y": ""} {
		if got := DatabaseName("dor_apims_", alias); got != want {
			t.Errorf("%q → %q, want %q", alias, got, want)
		}
	}
}
