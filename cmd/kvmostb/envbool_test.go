package main

import "testing"

func TestEnvBoolAccepts(t *testing.T) {
	for _, in := range []string{"true", "TRUE", " true ", "1", "yes", "Yes"} {
		if v, ok := envBool(in); !ok || !v {
			t.Errorf("envBool(%q) = %v,%v; want true,true", in, v, ok)
		}
	}
}

func TestEnvBoolRejects(t *testing.T) {
	for _, in := range []string{"off", "no", "enable", "2", "tru e", "on"} {
		if v, ok := envBool(in); ok || v {
			t.Errorf("envBool(%q) = %v,%v; want false,false", in, v, ok)
		}
	}
}

func TestEnvBoolAcceptsFalse(t *testing.T) {
	for _, in := range []string{"false", "FALSE", " 0 "} {
		if v, ok := envBool(in); !ok || v {
			t.Errorf("envBool(%q) = %v,%v; want false,true", in, v, ok)
		}
	}
}

func TestEnvBoolEmptyIsOff(t *testing.T) {
	if v, ok := envBool(""); !(ok && !v) {
		t.Errorf(`envBool("") = %v,%v; want true,false (unset = off, not error)`, v, ok)
	}
}
