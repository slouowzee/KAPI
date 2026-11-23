package extras

import "testing"

func TestSetFiles(t *testing.T) {
	var e Extras
	if err := e.SetFiles("readme, coc,release"); err != nil {
		t.Fatal(err)
	}
	if !e.Readme || !e.CodeOfConduct || !e.ReleasePlease || e.Security {
		t.Errorf("extras = %+v", e)
	}
	if err := e.SetFiles("none"); err != nil || e.Readme {
		t.Errorf("none must turn everything off: %+v, %v", e, err)
	}
	if err := e.SetFiles("readme,nope"); err == nil {
		t.Error("expected an error for an unknown name")
	}
}

func TestSummary(t *testing.T) {
	if got := (Extras{}).Summary(); got != "none" {
		t.Errorf("Summary() = %q, want none", got)
	}
	got := Extras{License: LICENSE_MIT, Updates: UPDATES_RENOVATE, Security: true}.Summary()
	if got != "MIT  ·  Renovate  ·  security" {
		t.Errorf("Summary() = %q", got)
	}
}

func TestValid(t *testing.T) {
	if !ValidLicense("") || !ValidLicense(LICENSE_GPL) || ValidLicense("wtfpl") {
		t.Error("ValidLicense")
	}
	if !ValidUpdates(UPDATES_DEPENDABOT) || ValidUpdates("greenkeeper") {
		t.Error("ValidUpdates")
	}
}
