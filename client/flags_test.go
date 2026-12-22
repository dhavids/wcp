package main

import "testing"

func TestParseArgsInlineEquals(t *testing.T) {
	f, err := ParseArgs([]string{"--host=https://example.test", "--key-len=20"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if f.Host != "https://example.test" {
		t.Errorf("Host = %q", f.Host)
	}
	if f.KeyLen != 20 {
		t.Errorf("KeyLen = %d, want 20", f.KeyLen)
	}
}

func TestParseArgsEachUnzip(t *testing.T) {
	f, err := ParseArgs([]string{"-e", "-u"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if !f.Each || !f.Unzip {
		t.Errorf("Each = %v, Unzip = %v, want both set", f.Each, f.Unzip)
	}
}

func TestParseArgsPositionalAndDoubleDash(t *testing.T) {
	f, err := ParseArgs([]string{"-n", "--", "-not-a-flag", "more text"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if !f.NoCopy {
		t.Error("NoCopy should be set")
	}
	if len(f.Args) != 2 || f.Args[0] != "-not-a-flag" || f.Args[1] != "more text" {
		t.Errorf("Args = %#v", f.Args)
	}
}

func TestParseArgsOutputFlag(t *testing.T) {
	f, err := ParseArgs([]string{"T12", "-o", "notes.txt"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if f.OutFile != "notes.txt" {
		t.Errorf("OutFile = %q", f.OutFile)
	}
	if len(f.Args) != 1 || f.Args[0] != "T12" {
		t.Errorf("Args = %#v", f.Args)
	}
}
