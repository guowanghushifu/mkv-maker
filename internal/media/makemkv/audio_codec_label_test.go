package makemkv

import "testing"

func TestNormalizeAudioCodecLabel(t *testing.T) {
	cases := []struct {
		name  string
		parts []string
		want  string
	}{
		{name: "DD 5.1 side", parts: []string{"DD", "5.1(side)"}, want: "DD.5.1"},
		{name: "DDplus stereo", parts: []string{"DDplus", "stereo"}, want: "DDP.2.0"},
		{name: "DDplus Atmos", parts: []string{"DDplus", "5.1", "Dolby Digital Plus Atmos"}, want: "DDP.Atmos.5.1"},
		{name: "TrueHD plain", parts: []string{"TrueHD", "7.1"}, want: "TrueHD.7.1"},
		{name: "TrueHD Atmos via CodecLong", parts: []string{"TrueHD", "7.1", "TrueHD Atmos"}, want: "TrueHD.Atmos.7.1"},
		{name: "DTS-HD MA plain", parts: []string{"DTS-HD MA", "7.1"}, want: "DTS-HD.MA.7.1"},
		{name: "DTS:X normalized to DTS-HD.MA", parts: []string{"DTS", "7.1", "DTS:X"}, want: "DTS-HD.MA.7.1"},
		{name: "DTS-X shortname normalized to DTS-HD.MA", parts: []string{"DTS-X", "7.1"}, want: "DTS-HD.MA.7.1"},
		{name: "DTS-HD MA DTS:X normalized to DTS-HD.MA", parts: []string{"DTS-HD MA", "7.1", "DTS:X Master Audio"}, want: "DTS-HD.MA.7.1"},
		{name: "DTS-HD HRA normalized to DTS-HD", parts: []string{"DTS-HD HRA", "5.1"}, want: "DTS-HD.5.1"},
		{name: "Unknown returns empty", parts: []string{"Unknown", "5.1"}, want: ""},
		{name: "Empty parts", parts: []string{"", "  "}, want: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeAudioCodecLabel(tc.parts...); got != tc.want {
				t.Fatalf("NormalizeAudioCodecLabel(%q) = %q, want %q", tc.parts, got, tc.want)
			}
		})
	}
}
