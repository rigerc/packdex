package model

import "testing"

func TestCheckPlayerName(t *testing.T) {
	for name, ok := range map[string]bool{
		"abc": true, "Steve_01": true, "a234567890123456": true,
		"": false, "ab": false, "a2345678901234567": false, "with space": false, "dash-ed": false, "abc\n": false, "Jürgen": false,
	} {
		err := CheckPlayerName(name)
		if (err == nil) != ok || err != nil && CodeOf(err) != CodeUsage {
			t.Errorf("CheckPlayerName(%q) = %v", name, err)
		}
	}
}
