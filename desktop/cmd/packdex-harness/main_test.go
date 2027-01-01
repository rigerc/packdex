package main

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	o, err := parse([]string{"-fixture", "busy", "-size", "860x560", "-dark", "-text", "1.5", "-button", "0", "-button", "1", "-folder", "/a"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if o.fixture != "busy" || o.width != 860 || o.height != 560 || !o.dark || o.text != 1.5 {
		t.Errorf("options = %+v", o)
	}
	if !slices.Equal(o.answers.buttons, []int{0, 1}) || !slices.Equal(o.answers.folders, []string{"/a"}) {
		t.Errorf("answers = %+v", o.answers)
	}
	for _, bad := range [][]string{
		{"-size", "860"}, {"-size", "0x10"}, {"-size", "ax10"}, {"-text", "0"}, {"-life", "0s"}, {"-button", "yes"}, {"pack"}, {"-nope"},
	} {
		if _, err := parse(bad, io.Discard); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestListNamesTheStates(t *testing.T) {
	var out bytes.Buffer
	if err := run(options{list: true}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"empty", "crashed-game", "offline"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in %q", want, out.String())
		}
	}
}
