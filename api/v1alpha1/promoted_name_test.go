package v1alpha1

import "testing"

func TestValidatePromotedName(t *testing.T) {
	for name, ok := range map[string]bool{
		"":                                true,
		"ubuntu-2604-base-v1-4-0-vsphere": true,
		"Ubuntu":                          false,
		"has space":                       false,
		"-leading":                        false,
	} {
		if err := validatePromotedName(name); (err == nil) != ok {
			t.Errorf("%q: err = %v, want ok=%v", name, err, ok)
		}
	}
}
