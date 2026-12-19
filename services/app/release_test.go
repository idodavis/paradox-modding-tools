package app

import "testing"

func TestService_FindUpdate(t *testing.T) {
	service := makeService(t, "{}")

	if got, err := service.FindUpdate(); got != "" || err != nil {
		t.Errorf("FindUpdate() in a dev build = %q, %v, want no update and no error", got, err)
	}
}

func TestService_InstallRelease(t *testing.T) {
	service := makeService(t, "{}")

	if err := service.InstallRelease("0.7.1"); err == nil {
		t.Error(`InstallRelease("0.7.1") in a dev build returned no error, want one`)
	}
}
