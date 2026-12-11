package media

import "testing"

func TestHasDolbyVisionSignal(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "dvhe fourcc", raw: "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+FEL+RPU)", want: true},
		{name: "dvh1 fourcc", raw: "DVH1.08.06 BL+RPU", want: true},
		{name: "dvav fourcc", raw: "MPEG-4 AVC (dvav.09.01 BL+EL+RPU)", want: true},
		{name: "dva1 fourcc", raw: "dva1.09.01", want: true},
		{name: "dolby vision text", raw: "1080p / Dolby Vision FEL / BT.2020", want: true},
		{name: "hdr10 only", raw: "MpegH HEVC Main10@L5.1 HDR10", want: false},
		{name: "words containing fel without dv", raw: "Main 10 Profile / felidae", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasDolbyVisionSignal(tc.raw); got != tc.want {
				t.Fatalf("HasDolbyVisionSignal(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseDolbyVisionProfile(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "makemkv dvhe 07 fel",
			raw:  "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+FEL+RPU)",
			want: "P7 FEL",
		},
		{
			name: "makemkv dvhe 07 mel",
			raw:  "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+MEL+RPU)",
			want: "P7 MEL",
		},
		{
			name: "makemkv dvh1 07 fel",
			raw:  "MpegH HEVC Main10@L5.1 (dvh1.07.06 BL+FEL+RPU)",
			want: "P7 FEL",
		},
		{
			name: "makemkv dvhe 07 generic EL",
			raw:  "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+EL+RPU)",
			want: "P7",
		},
		{
			name: "makemkv dvhe 07 BL+RPU",
			raw:  "MpegH HEVC Main10@L5.1 (dvhe.07.06 BL+RPU)",
			want: "P7",
		},
		{
			name: "makemkv dvhe 08",
			raw:  "MpegH HEVC Main10@L5.1 (dvhe.08.06 BL+RPU)",
			want: "P8",
		},
		{
			name: "makemkv dvhe 05",
			raw:  "MpegH HEVC Main10@L5.1 (dvhe.05.06 BL+RPU)",
			want: "P5",
		},
		{
			name: "bdinfo dolby vision fel",
			raw:  "1080p / 23.976 fps / 16:9 / Main 10 @ Level 5.1 @ High / 4:2:0 / 10 bits / 1000nits / Dolby Vision FEL / BT.2020",
			want: "P7 FEL",
		},
		{
			name: "bdinfo dolby vision mel",
			raw:  "1080p / 23.976 fps / 16:9 / Main 10 / Dolby Vision MEL / BT.2020",
			want: "P7 MEL",
		},
		{
			name: "bdinfo dolby vision profile 7.6 fel normalizes level away",
			raw:  "2160p / Dolby Vision Profile 7.6 FEL / BT.2020",
			want: "P7 FEL",
		},
		{
			name: "bdinfo dolby vision profile 8.1",
			raw:  "2160p / Dolby Vision Profile 8.1 / BT.2020",
			want: "P8.1",
		},
		{
			name: "bdinfo generic enhancement layer without fel or mel",
			raw:  "1080p / 23.976 fps / 16:9 / Main 10 / Dolby Vision Enhancement Layer",
			want: "",
		},
		{
			name: "non-dv ignores Main 10 Profile and substring fel or mel",
			raw:  "2160p / Main 10 Profile / HDR10 / felidae / melody",
			want: "",
		},
		{
			name: "Main 10 Profile before Dolby Vision does not misparse as P10",
			raw:  "2160p / Main 10 Profile / Dolby Vision Enhancement Layer",
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseDolbyVisionProfile(tc.raw); got != tc.want {
				t.Fatalf("ParseDolbyVisionProfile(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestFormatVideoSourceAttributes(t *testing.T) {
	cases := []struct {
		name       string
		codec      string
		resolution string
		hdrType    string
		dvProfile  string
		want       string
	}{
		{
			name:       "dv hdr with p7 fel",
			codec:      "HEVC",
			resolution: "2160p",
			hdrType:    "DV.HDR",
			dvProfile:  "P7 FEL",
			want:       "HEVC / 2160p / DV.HDR (P7 FEL)",
		},
		{
			name:       "dv hdr with p7 mel",
			codec:      "HEVC",
			resolution: "2160p",
			hdrType:    "DV.HDR",
			dvProfile:  "P7 MEL",
			want:       "HEVC / 2160p / DV.HDR (P7 MEL)",
		},
		{
			name:       "dv hdr10+ with p7 fel",
			codec:      "HEVC",
			resolution: "2160p",
			hdrType:    "DV.HDR10+",
			dvProfile:  "P7 FEL",
			want:       "HEVC / 2160p / DV.HDR10+ (P7 FEL)",
		},
		{
			name:       "dv hdr without profile",
			codec:      "HEVC",
			resolution: "2160p",
			hdrType:    "DV.HDR",
			dvProfile:  "",
			want:       "HEVC / 2160p / DV.HDR",
		},
		{
			name:       "hdr only",
			codec:      "HEVC",
			resolution: "2160p",
			hdrType:    "HDR",
			dvProfile:  "",
			want:       "HEVC / 2160p / HDR",
		},
		{
			name:       "sdr only",
			codec:      "AVC",
			resolution: "1080p",
			hdrType:    "",
			dvProfile:  "",
			want:       "AVC / 1080p",
		},
		{
			name:       "avoids duplicate profile when hdrType already includes parentheses",
			codec:      "HEVC",
			resolution: "2160p",
			hdrType:    "DV.HDR (P7 FEL)",
			dvProfile:  "P7 FEL",
			want:       "HEVC / 2160p / DV.HDR (P7 FEL)",
		},
		{
			name:       "handles missing hdrType with dvProfile",
			codec:      "HEVC",
			resolution: "2160p",
			hdrType:    "",
			dvProfile:  "P7 FEL",
			want:       "HEVC / 2160p / P7 FEL",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatVideoSourceAttributes(tc.codec, tc.resolution, tc.hdrType, tc.dvProfile)
			if got != tc.want {
				t.Fatalf("FormatVideoSourceAttributes(%q, %q, %q, %q) = %q, want %q",
					tc.codec, tc.resolution, tc.hdrType, tc.dvProfile, got, tc.want)
			}
		})
	}
}
