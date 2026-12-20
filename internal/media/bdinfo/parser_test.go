package bdinfo

import (
	"reflect"
	"testing"
)

const sampleBDInfo = `Disc Title: Nightcrawler
Disc Label: NIGHTCRAWLER_UHD

PLAYLIST REPORT:

Name:                   00800.MPLS
Length:                 1:57:49.645 (h:m:s.ms)

VIDEO:

Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-H HEVC Video       57999 kbps          2160p / 23.976 fps / 16:9 / Main 10 / HDR10 / BT.2020
* MPEG-H HEVC Video     2100 kbps           1080p / 23.976 fps / 16:9 / Main 10 / Dolby Vision Enhancement Layer

AUDIO:

Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Dolby TrueHD/Atmos Audio        English         3984 kbps       7.1 / 48 kHz / 3984 kbps / 24-bit
Dolby Digital Audio             Chinese         640 kbps        5.1 / 48 kHz / 640 kbps / 普通话
DTS-HD Master Audio             Chinese         2123 kbps       5.1 / 48 kHz / 2123 kbps / 国配简体特效

SUBTITLES:

Language                        Bitrate         Description
--------                        -------         -----------
Chinese                         23.123 kbps     国配简体特效
English                         18.200 kbps     简英特效
English                         17.000 kbps

FILES:

Name            Time In         Length          Size            Total Bitrate
----            -------         ------          ----            -------------
00005.M2TS      0:00:00.000     1:57:49.645     86,624,038,080  76,229`

func TestParseExtractsPlaylistAndFrontendFieldsFromTables(t *testing.T) {
	parsed, err := Parse(sampleBDInfo)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if parsed.PlaylistName != "00800.MPLS" {
		t.Fatalf("expected playlist 00800.MPLS, got %q", parsed.PlaylistName)
	}
	if parsed.DiscTitle != "Nightcrawler" {
		t.Fatalf("expected disc title Nightcrawler, got %q", parsed.DiscTitle)
	}
	if parsed.Duration != "1:57:49.645 (h:m:s.ms)" {
		t.Fatalf("expected duration 1:57:49.645 (h:m:s.ms), got %q", parsed.Duration)
	}
	if parsed.RawText != sampleBDInfo {
		t.Fatalf("expected raw text to be preserved")
	}
	if parsed.Video.Codec != "HEVC" {
		t.Fatalf("expected HEVC video codec, got %q", parsed.Video.Codec)
	}
	if parsed.Video.Resolution != "2160p" {
		t.Fatalf("expected 2160p resolution, got %q", parsed.Video.Resolution)
	}
	if parsed.Video.HDRType != "DV.HDR" {
		t.Fatalf("expected DV.HDR type, got %q", parsed.Video.HDRType)
	}
	if !parsed.DVMergeEnabled {
		t.Fatal("expected DV merge to be enabled when hidden DV enhancement row exists")
	}

	expectedAudio := []string{
		"English Dolby TrueHD/Atmos Audio",
		"普通话",
		"国配简体特效",
	}
	if !reflect.DeepEqual(parsed.AudioLabels, expectedAudio) {
		t.Fatalf("expected audio labels %+v, got %+v", expectedAudio, parsed.AudioLabels)
	}

	expectedSubtitles := []string{
		"国配简体特效",
		"简英特效",
		"English",
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, expectedSubtitles) {
		t.Fatalf("expected subtitle labels %+v, got %+v", expectedSubtitles, parsed.SubtitleLabels)
	}
	expectedSubtitleLanguages := []string{
		"Chinese",
		"English",
		"English",
	}
	if !reflect.DeepEqual(parsed.SubtitleLanguages, expectedSubtitleLanguages) {
		t.Fatalf("expected subtitle languages %+v, got %+v", expectedSubtitleLanguages, parsed.SubtitleLanguages)
	}
	if !reflect.DeepEqual(parsed.AudioCodecs, []string{"TrueHD", "DD", "DTS-HD.MA"}) {
		t.Fatalf("expected audio codecs [TrueHD DD DTS-HD.MA], got %+v", parsed.AudioCodecs)
	}
	if !reflect.DeepEqual(parsed.AudioChannels, []string{"7.1", "5.1", "5.1"}) {
		t.Fatalf("expected audio channels [7.1 5.1 5.1], got %+v", parsed.AudioChannels)
	}
}

func TestParseExtractsSubtitleLanguageFromCodecLanguageBitrateDescriptionTable(t *testing.T) {
	raw := `PLAYLIST REPORT:
Name: 00800.MPLS

SUBTITLES:

Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         54.085 kbps
Presentation Graphics           French          43.255 kbps
Presentation Graphics           Chinese         31.415 kbps                    简体中文特效
`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if !reflect.DeepEqual(parsed.SubtitleLanguages, []string{"English", "French", "Chinese"}) {
		t.Fatalf("expected subtitle languages from Language column, got %+v", parsed.SubtitleLanguages)
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, []string{"English", "French", "简体中文特效"}) {
		t.Fatalf("expected subtitle labels to preserve display text, got %+v", parsed.SubtitleLabels)
	}
}

func TestParseExtractsSubtitleDescriptionWhenBitrateAndDescriptionUseSingleSpace(t *testing.T) {
	raw := `PLAYLIST REPORT:
Name: 00801.MPLS

SUBTITLES:

Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         126.713 kbps 简英特效
`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if !reflect.DeepEqual(parsed.SubtitleLanguages, []string{"Chinese"}) {
		t.Fatalf("expected subtitle language Chinese, got %+v", parsed.SubtitleLanguages)
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, []string{"简英特效"}) {
		t.Fatalf("expected subtitle label 简英特效, got %+v", parsed.SubtitleLabels)
	}
}

func TestParseSkipsHiddenAudioAndSubtitleRowsButKeepsHiddenDVVideo(t *testing.T) {
	raw := `PLAYLIST REPORT:
Name: 00802.MPLS

VIDEO:
Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-H HEVC Video       57999 kbps          2160p / 23.976 fps / 16:9 / Main 10 / HDR10 / BT.2020
* MPEG-H HEVC Video     2100 kbps           1080p / 23.976 fps / 16:9 / Main 10 / Dolby Vision Enhancement Layer

AUDIO:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Dolby TrueHD/Atmos Audio        English         3984 kbps       7.1 / 48 kHz / 3984 kbps / 24-bit
* Dolby Digital Audio           Chinese         640 kbps        5.1 / 48 kHz / 640 kbps / 普通话
DTS-HD Master Audio             Japanese        2123 kbps       5.1 / 48 kHz / 2123 kbps / 日语评论音轨

SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         54.085 kbps
* Presentation Graphics         Chinese         31.415 kbps                    简体中文特效
Presentation Graphics           Japanese        30.071 kbps                    日文注释
`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if !reflect.DeepEqual(parsed.AudioLabels, []string{"English Dolby TrueHD/Atmos Audio", "日语评论音轨"}) {
		t.Fatalf("expected hidden audio row to be skipped, got %+v", parsed.AudioLabels)
	}
	if !reflect.DeepEqual(parsed.AudioLanguages, []string{"English", "Japanese"}) {
		t.Fatalf("expected visible audio languages only, got %+v", parsed.AudioLanguages)
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, []string{"English", "日文注释"}) {
		t.Fatalf("expected hidden subtitle row to be skipped, got %+v", parsed.SubtitleLabels)
	}
	if !reflect.DeepEqual(parsed.SubtitleLanguages, []string{"English", "Japanese"}) {
		t.Fatalf("expected visible subtitle languages only, got %+v", parsed.SubtitleLanguages)
	}
	if parsed.Video.HDRType != "DV.HDR" || !parsed.DVMergeEnabled {
		t.Fatalf("expected hidden DV video row to remain effective, got video=%+v merge=%v", parsed.Video, parsed.DVMergeEnabled)
	}
}

func TestParseReturnsErrorWhenNoRecognizedFields(t *testing.T) {
	_, err := Parse("this is not a bdinfo log")
	if err == nil {
		t.Fatal("expected Parse to return error for unrecognized input")
	}
}

func TestParseSupportsLegacySingleLineFormat(t *testing.T) {
	raw := `
PLAYLIST: 00800.MPLS
VIDEO: MPEG-H HEVC Video / 57999 kbps / 2160p / 23.976 fps / HDR10
AUDIO: English / Dolby TrueHD/Atmos Audio / 7.1 / 48 kHz / 3984 kbps / 24-bit
SUBTITLE: Chinese / 国配简体特效
`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if parsed.PlaylistName != "00800.MPLS" {
		t.Fatalf("expected playlist 00800.MPLS, got %q", parsed.PlaylistName)
	}
	if len(parsed.AudioLabels) != 1 || parsed.AudioLabels[0] == "" {
		t.Fatalf("expected one parsed audio label, got %+v", parsed.AudioLabels)
	}
	if len(parsed.SubtitleLabels) != 1 || parsed.SubtitleLabels[0] != "国配简体特效" {
		t.Fatalf("expected legacy subtitle label to be preserved, got %+v", parsed.SubtitleLabels)
	}
}

func TestParseStripsEmbeddedMetadataBeforeChineseAudioSuffix(t *testing.T) {
	raw := `PLAYLIST REPORT:
Name: 00003.MPLS

AUDIO:

Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Dolby TrueHD/Atmos Audio        English         3886 kbps       7.1 / 48 kHz / 3246 kbps / 16-bit (AC3 Embedded: 5.1 / 48 kHz / 640 kbps / DN -29dB)   英文次世代全景声
`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if len(parsed.AudioLabels) != 1 {
		t.Fatalf("expected one parsed audio label, got %+v", parsed.AudioLabels)
	}
	if parsed.AudioLabels[0] != "英文次世代全景声" {
		t.Fatalf("expected cleaned chinese audio suffix, got %+v", parsed.AudioLabels)
	}
}

func TestParseNormalizesUnicodeWhitespaceAndFullwidthColons(t *testing.T) {
	raw := `DISC INFO：

Disc Title：     Dame, König, As, Spion - 4K UHD

PLAYLIST REPORT：

Name：                   00002.MPLS
Length：                 2:07:22.134 (h:m:s.ms)

VIDEO：

Codec                   Bitrate             Description     
-----                   -------             -----------     
MPEG-H HEVC Video       77112 kbps          2160p / 23.976 fps / 16:9 / Main 10 @ Level 5.1 @ High / 4:2:0 / 10 bits / HDR10 / Limited Range / BT.2020 / 
* MPEG-H HEVC Video     76 kbps             1080p / 23.976 fps / 16:9 / Main 10 @ Level 5.1 @ High / 4:2:0 / 10 bits / Dolby Vision / Limited Range / BT.2020 /

AUDIO：

Codec                           Language        Bitrate         Description     
-----                           --------        -------         -----------     
DTS-HD Master Audio             German          2358 kbps       5.1 / 48 kHz /  2358 kbps / 24-bit
DTS-HD Master Audio             English         3230 kbps       5.1 / 48 kHz /  3230 kbps / 24-bit
Dolby Digital Audio             Chinese         192 kbps        2.0 / 48 kHz /   192 kbps / 普通话

SUBTITLES：

Codec                           Language        Bitrate         Description     
-----                           --------        -------         -----------     
Presentation Graphics           German          0.945 kbps
Presentation Graphics           English         25.265 kbps
Presentation Graphics           Chinese         99.216 kbps                     简体中文`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if parsed.RawText != raw {
		t.Fatal("expected raw text to be preserved exactly")
	}
	if parsed.DiscTitle != "Dame, König, As, Spion - 4K UHD" {
		t.Fatalf("expected normalized disc title, got %q", parsed.DiscTitle)
	}
	if parsed.PlaylistName != "00002.MPLS" {
		t.Fatalf("expected playlist 00002.MPLS, got %q", parsed.PlaylistName)
	}
	if parsed.Duration != "2:07:22.134 (h:m:s.ms)" {
		t.Fatalf("expected normalized duration, got %q", parsed.Duration)
	}
	if parsed.Video.Codec != "HEVC" {
		t.Fatalf("expected HEVC video codec, got %q", parsed.Video.Codec)
	}
	if parsed.Video.Resolution != "2160p" {
		t.Fatalf("expected 2160p resolution, got %q", parsed.Video.Resolution)
	}
	if parsed.Video.HDRType != "DV.HDR" {
		t.Fatalf("expected DV.HDR type, got %q", parsed.Video.HDRType)
	}
	if !reflect.DeepEqual(parsed.AudioLabels, []string{"German DTS-HD Master Audio", "English DTS-HD Master Audio", "普通话"}) {
		t.Fatalf("expected normalized audio labels, got %+v", parsed.AudioLabels)
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, []string{"German", "English", "简体中文"}) {
		t.Fatalf("expected normalized subtitle labels, got %+v", parsed.SubtitleLabels)
	}
}

func TestParseKeepsLabelAndLanguageSlicesAlignedWhenTrackHasEmptyLabel(t *testing.T) {
	raw := `PLAYLIST: 00805.MPLS
AUDIO: /
AUDIO: English / Dolby Digital Audio / 5.1
SUBTITLE: /
SUBTITLE: Chinese / 简体中文`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if len(parsed.AudioLabels) != len(parsed.AudioLanguages) {
		t.Fatalf("expected audio slices to have equal lengths, got labels=%+v langs=%+v",
			parsed.AudioLabels, parsed.AudioLanguages)
	}
	if len(parsed.SubtitleLabels) != len(parsed.SubtitleLanguages) {
		t.Fatalf("expected subtitle slices to have equal lengths, got labels=%+v langs=%+v",
			parsed.SubtitleLabels, parsed.SubtitleLanguages)
	}
	if !reflect.DeepEqual(parsed.AudioLabels, []string{"", "English Dolby Digital Audio"}) {
		t.Fatalf("expected empty placeholder label before English audio, got %+v", parsed.AudioLabels)
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, []string{"", "简体中文"}) {
		t.Fatalf("expected empty placeholder label before Chinese subtitle, got %+v", parsed.SubtitleLabels)
	}
}

func TestParseMixedCasePrefixesAndFullReportWithQuickSummary(t *testing.T) {
	raw := `DISC TITLE:    Test Dolby Vision Movie
PLAYLIST REPORT:
NAME:          00800.MPLS (angle 1)
LENGTH:        1:45:00.000 (h:m:s.ms)

VIDEO:
Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-H HEVC Video       40000 kbps          2160p / 23.976 fps / HDR10+ / BT.2020

AUDIO:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
DTS-HD Master Audio             English         4000 kbps       7.1 / 48 kHz / 4000 kbps / 24-bit (DTS Core: 5.1 / 48 kHz / 1509 kbps)  DTS:X MA
Dolby Digital Audio             Chinese         640 kbps        5.1 / 48 kHz / 640 kbps (AC3 Embedded: 5.1 / 48 kHz / 640 kbps) TVB粤语

SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         25.000 kbps     Signs & Songs
Presentation Graphics           Chinese         35.000 kbps     DIY简中  特效
[code]should be ignored[/code]
01. 00:05:12.000 Chapter 1

CHAPTERS:
Number          Time In         Length          Name
1               0:00:00.000     0:05:00.000     Intro

STREAM DIAGNOSTICS:
File            PID             Type            Codec
00001.M2TS      4113 (0x1011)   Video           HEVC

QUICK SUMMARY:
Disc Title: Test Dolby Vision Movie
Video: MPEG-H HEVC Video / 40000 kbps / 2160p
Audio: English / DTS-HD Master Audio / 7.1
Subtitle: Chinese / Duplicate`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if parsed.DiscTitle != "Test Dolby Vision Movie" {
		t.Fatalf("expected DiscTitle, got %q", parsed.DiscTitle)
	}
	if parsed.PlaylistName != "00800.MPLS" {
		t.Fatalf("expected clean 00800.MPLS, got %q", parsed.PlaylistName)
	}
	if parsed.Duration != "1:45:00.000 (h:m:s.ms)" {
		t.Fatalf("expected Duration, got %q", parsed.Duration)
	}
	if parsed.Video.HDRType != "HDR10+" || parsed.DVMergeEnabled {
		t.Fatalf("expected HDR10+ without DV from VIDEO section despite Disc Title text, got video=%+v dv=%v", parsed.Video, parsed.DVMergeEnabled)
	}
	if !reflect.DeepEqual(parsed.AudioLabels, []string{"DTS:X MA", "TVB粤语"}) {
		t.Fatalf("expected preserved custom audio labels, got %+v", parsed.AudioLabels)
	}
	if !reflect.DeepEqual(parsed.AudioCodecs, []string{"DTS-HD.MA", "DD"}) {
		t.Fatalf("expected audio codecs [DTS-HD.MA DD], got %+v", parsed.AudioCodecs)
	}
	if !reflect.DeepEqual(parsed.AudioChannels, []string{"7.1", "5.1"}) {
		t.Fatalf("expected audio channels [7.1 5.1], got %+v", parsed.AudioChannels)
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, []string{"Signs & Songs", "DIY简中 特效"}) {
		t.Fatalf("expected non-duplicated subtitle labels without garbage lines, got %+v", parsed.SubtitleLabels)
	}
}

func TestParsePreservesASCIIPrefixedChineseAndInterlacedHLGVideo(t *testing.T) {
	raw := `PLAYLIST REPORT:
Name: 00001.MPLS

VIDEO:
Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-4 AVC Video        25000 kbps          1080i / 29.970 fps / HLG / BT.2020

AUDIO:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Dolby Digital Audio             Chinese         640 kbps        2.0 / 48 kHz / 640 kbps / CCTV6国语
Dolby Digital Audio             Chinese         640 kbps        2.0 / 48 kHz / 640 kbps / 国语 / 粤语
Dolby Digital Audio             Chinese         640 kbps        2.0 / 48 kHz / 640 kbps / [特效]简体

SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         20.000 kbps     CHS
Presentation Graphics           Chinese         21.000 kbps     CHT`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if parsed.Video.Codec != "AVC" || parsed.Video.Resolution != "1080i" || parsed.Video.HDRType != "HLG" {
		t.Fatalf("unexpected video: %+v", parsed.Video)
	}
	if !reflect.DeepEqual(parsed.AudioLabels, []string{"CCTV6国语", "国语 / 粤语", "[特效]简体"}) {
		t.Fatalf("expected preserved ASCII-prefixed Han labels, got %+v", parsed.AudioLabels)
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, []string{"CHS", "CHT"}) {
		t.Fatalf("expected subtitle labels [CHS CHT], got %+v", parsed.SubtitleLabels)
	}
}

func TestParseExtractsDVProfileAndFormattedVideoName(t *testing.T) {
	cases := []struct {
		name        string
		raw         string
		wantProfile string
		wantName    string
		wantHDR     string
	}{
		{
			name: "Dolby Vision FEL",
			raw: `PLAYLIST REPORT:
Name: 00800.MPLS

VIDEO:
Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-H HEVC Video       44336 kbps          2160p / 23.976 fps / 16:9 / Main 10 @ Level 5.1 @ High / 4:2:0 / 10 bits / 1000nits / HDR10 / BT.2020
* MPEG-H HEVC Video     4970 kbps (10.08%)  1080p / 23.976 fps / 16:9 / Main 10 @ Level 5.1 @ High / 4:2:0 / 10 bits / 1000nits / Dolby Vision FEL / BT.2020`,
			wantProfile: "P7 FEL",
			wantName:    "HEVC / 2160p / DV.HDR (P7 FEL)",
			wantHDR:     "DV.HDR",
		},
		{
			name: "Dolby Vision MEL",
			raw: `PLAYLIST REPORT:
Name: 00800.MPLS

VIDEO:
Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-H HEVC Video       50000 kbps          2160p / 23.976 fps / 16:9 / Main 10 / HDR10 / BT.2020
* MPEG-H HEVC Video     800 kbps            1080p / 23.976 fps / 16:9 / Main 10 / Dolby Vision MEL / BT.2020`,
			wantProfile: "P7 MEL",
			wantName:    "HEVC / 2160p / DV.HDR (P7 MEL)",
			wantHDR:     "DV.HDR",
		},
		{
			name: "Dolby Vision Enhancement Layer without FEL or MEL",
			raw: `PLAYLIST REPORT:
Name: 00800.MPLS

VIDEO:
Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-H HEVC Video       57999 kbps          2160p / 23.976 fps / 16:9 / Main 10 / HDR10 / BT.2020
* MPEG-H HEVC Video     2100 kbps           1080p / 23.976 fps / 16:9 / Main 10 / Dolby Vision Enhancement Layer`,
			wantProfile: "",
			wantName:    "HEVC / 2160p / DV.HDR",
			wantHDR:     "DV.HDR",
		},
		{
			name: "HDR10 only",
			raw: `PLAYLIST REPORT:
Name: 00800.MPLS

VIDEO:
Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-H HEVC Video       57999 kbps          2160p / 23.976 fps / 16:9 / Main 10 / HDR10 / BT.2020`,
			wantProfile: "",
			wantName:    "HEVC / 2160p / HDR",
			wantHDR:     "HDR",
		},
		{
			name: "SDR only",
			raw: `PLAYLIST REPORT:
Name: 00800.MPLS

VIDEO:
Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-4 AVC Video        30000 kbps          1080p / 23.976 fps / 16:9 / High Profile 4.1`,
			wantProfile: "",
			wantName:    "AVC / 1080p",
			wantHDR:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := Parse(tc.raw)
			if err != nil {
				t.Fatalf("Parse error: %v", err)
			}
			if parsed.Video.DVProfile != tc.wantProfile {
				t.Fatalf("DVProfile = %q, want %q", parsed.Video.DVProfile, tc.wantProfile)
			}
			if parsed.Video.Name != tc.wantName {
				t.Fatalf("Video.Name = %q, want %q", parsed.Video.Name, tc.wantName)
			}
			if parsed.Video.HDRType != tc.wantHDR {
				t.Fatalf("Video.HDRType = %q, want %q", parsed.Video.HDRType, tc.wantHDR)
			}
		})
	}
}

func TestExtractMovieTitle(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "dot separated release title",
			raw:  "Spider-Man.Brand.New.Day.2026.UHD.BluRay.2160p.HEVC.Atmos.TrueHD7.1-nn@CHDBits",
			want: "Spider-Man.Brand.New.Day.2026",
		},
		{
			name: "bilingual release title with region before UHD",
			raw:  "英国病人.The.English.Patient.1996.USA.UHD.Blu-ray.2160p.DV.HDR.HEVC.DTS-HD.MA.5.1-sh@CHDBits",
			want: "英国病人.The.English.Patient.1996",
		},
		{
			name: "space separated release title",
			raw:  "Oppenheimer 2023 UHD BluRay 2160p HEVC DTS-HD MA 5.1",
			want: "Oppenheimer 2023",
		},
		{
			name: "underscore separated release title",
			raw:  "The_Dark_Knight_2008_UHD_BluRay_2160p_HEVC",
			want: "The_Dark_Knight_2008",
		},
		{
			name: "parenthesized year with spaces",
			raw:  "Nightcrawler (2014) UHD BluRay 2160p HEVC",
			want: "Nightcrawler (2014)",
		},
		{
			name: "parenthesized year with dots",
			raw:  "Nightcrawler.(2014).UHD.BluRay.2160p.HEVC",
			want: "Nightcrawler.(2014)",
		},
		{
			name: "bracketed year",
			raw:  "Nightcrawler [2014] 1080p BluRay AVC",
			want: "Nightcrawler [2014]",
		},
		{
			name: "fullwidth parenthesized year with Chinese title",
			raw:  "蜘蛛侠（2026）UHD.BluRay.2160p.HEVC",
			want: "蜘蛛侠（2026）",
		},
		{
			name: "Chinese title dot separated",
			raw:  "蜘蛛侠.2026.USA.UHD.BluRay.2160p.HEVC",
			want: "蜘蛛侠.2026",
		},
		{
			name: "year inside title plus release year",
			raw:  "2001.A.Space.Odyssey.1968.UHD.BluRay.2160p.HEVC.DTS-HD.MA.5.1-Group",
			want: "2001.A.Space.Odyssey.1968",
		},
		{
			name: "future year inside title plus release year",
			raw:  "Blade.Runner.2049.2017.UHD.BluRay.2160p.HEVC.TrueHD.7.1.Atmos-Group",
			want: "Blade.Runner.2049.2017",
		},
		{
			name: "year-only movie title plus release year",
			raw:  "1917.2019.UHD.BluRay.2160p.HEVC.TrueHD.7.1.Atmos-Group",
			want: "1917.2019",
		},
		{
			name: "year-only movie title without second year",
			raw:  "1917.UHD.BluRay.2160p.HEVC",
			want: "1917",
		},
		{
			name: "BT.2020 later in release metadata",
			raw:  "Movie.Name.2024.UHD.BluRay.2160p.HDR10.BT.2020.HEVC",
			want: "Movie.Name.2024",
		},
		{
			name: "BT.2020 directly following release year",
			raw:  "Movie.Name.2024.BT.2020.HEVC",
			want: "Movie.Name.2024",
		},
		{
			name: "BT.2020 without release year stays unchanged",
			raw:  "Some.Movie.BT.2020.HEVC",
			want: "Some.Movie.BT.2020.HEVC",
		},
		{
			name: "release group with tracker right after year",
			raw:  "Spider-Man.Brand.New.Day.2026-nn@CHDBits",
			want: "Spider-Man.Brand.New.Day.2026",
		},
		{
			name: "plain title without year",
			raw:  "Nightcrawler",
			want: "Nightcrawler",
		},
		{
			name: "plain title ending with year",
			raw:  "The Amateur 2025",
			want: "The Amateur 2025",
		},
		{
			name: "plain title ending with parenthesized year",
			raw:  "Nightcrawler (2014)",
			want: "Nightcrawler (2014)",
		},
		{
			name: "non-year title with 4K UHD suffix stays unchanged",
			raw:  "Dame, König, As, Spion - 4K UHD",
			want: "Dame, König, As, Spion - 4K UHD",
		},
		{
			name: "title starting with year without metadata",
			raw:  "2001: A Space Odyssey",
			want: "2001: A Space Odyssey",
		},
		{
			name: "title starting with year and trailing 4K UHD stays unchanged",
			raw:  "2001: A Space Odyssey - 4K UHD",
			want: "2001: A Space Odyssey - 4K UHD",
		},
		{
			name: "Chinese title starting with year and trailing 4K UHD stays unchanged",
			raw:  "2001：太空漫游 - 4K UHD",
			want: "2001：太空漫游 - 4K UHD",
		},
		{
			name: "unclosed bracket around year stays unchanged",
			raw:  "Nightcrawler (2014 - Extended) 2160p UHD",
			want: "Nightcrawler (2014 - Extended) 2160p UHD",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractMovieTitle(tc.raw); got != tc.want {
				t.Fatalf("ExtractMovieTitle(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseExtractsMovieTitleUpToYearFromReleaseStyleDiscTitle(t *testing.T) {
	raw := `DISC INFO:

Disc Title:     Spider-Man.Brand.New.Day.2026.UHD.BluRay.2160p.HEVC.Atmos.TrueHD7.1-nn@CHDBits
Disc Size:      90,000,000,000 bytes

PLAYLIST REPORT:

Name:                   00800.MPLS
Length:                 2:15:00.000 (h:m:s.ms)

VIDEO:

Codec                   Bitrate             Description
-----                   -------             -----------
MPEG-H HEVC Video       60000 kbps          2160p / 23.976 fps / 16:9 / Main 10 / HDR10 / BT.2020`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if parsed.DiscTitle != "Spider-Man.Brand.New.Day.2026" {
		t.Fatalf("expected DiscTitle Spider-Man.Brand.New.Day.2026, got %q", parsed.DiscTitle)
	}
	if parsed.RawText != raw {
		t.Fatal("expected RawText to be preserved")
	}
}

func TestParseBDInfo08xTenetReportStripsTechnicalSubtitleMetadata(t *testing.T) {
	raw := `DISC INFO:
Disc Title:    Tenet
Disc Label:   Tenet_2020_ULTRA_HD@X-MAN
Disc Size:      79,893,785,433 bytes
Protection:     AACS2
Extras:         Ultra HD, BD-Java
BDInfo:         0.8.0.1b

PLAYLIST REPORT:

Name:           00450.MPLS
Length:         02:30:10.001 (h:m:s.ms)
Size:           78,922,973,184 bytes
Total Bitrate:  70.08 Mbps

VIDEO:

Codec                              Bitrate              Description    
---------------                   -------------          -----------    
MPEG-H HEVC Video       57,450 kbps         2160p / 23.976 fps / 16:9 / Main 10 @ Level 5.1 @ High / 4:2:0 / 10 bits / HDR10 / Limited Range / BT.2020 / PQ / BT.2020 non-constant / Mastering display color primaries: Display P3 / Mastering display luminance: min: 0.0050 cd/m2, max: 4000.0000 cd/m2 / Maximum Content Light Level: 349 cd / m2 / Maximum Frame-Average Light Level: 86 cd/m2

AUDIO:

Codec                                  Language         Bitrate        Description    
---------------                       -------------       -------------     -----------    
DTS-HD Master Audio             English          4036 kbps      5.1 / 48 kHz /  4036 kbps / 24-bit (DTS Core: 5.1 / 48 kHz /  1509 kbps / 24-bit)
Dolby Digital Audio                 English           640 kbps       5.1 / 48 kHz /   640 kbps / DN -27dB
DTS-HD Master Audio             Chinese         4032 kbps      5.1 / 48 kHz /  4032 kbps / 24-bit (DTS Core: 5.1 / 48 kHz /  1509 kbps / 24-bit) 长译国配

SUBTITLES:

Codec                                Language         Bitrate         Description    
---------------                      -------------      -------------      -----------    
Presentation Graphics             English         35.64 kbps      1920x1080 / 2137 Captions
Presentation Graphics             Chinese        29.36 kbps      1920x1080 / 1675 Captions 繁体中文
Presentation Graphics             Chinese        31.19 kbps      1920x1080 / 1760 Captions 简体中文
Presentation Graphics             Chinese        29.26 kbps      1920x1080 / 1820 Captions 粤语繁体
Presentation Graphics             Chinese      120.72 kbps       1920x1080 / 10202 Captions (1568 Forced Captions) 国配简体特效（对应长译）
Presentation Graphics             Chinese      150.99 kbps       1920x1080 / 9226 Captions (3862 Forced Captions) 简英双语特效（对应原声）

FILES:

Name            Time In         Length          Size            Total Bitrate  
--------------- -------------   -------------   -------------   -------------  
00003.M2TS      0:00:00.000     2:30:10.001     78,922,973,184  70,076 kbps  `

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if parsed.PlaylistName != "00450.MPLS" {
		t.Fatalf("PlaylistName = %q, want %q", parsed.PlaylistName, "00450.MPLS")
	}
	if parsed.DiscTitle != "Tenet" {
		t.Fatalf("DiscTitle = %q, want %q", parsed.DiscTitle, "Tenet")
	}
	if parsed.Duration != "02:30:10.001 (h:m:s.ms)" {
		t.Fatalf("Duration = %q, want %q", parsed.Duration, "02:30:10.001 (h:m:s.ms)")
	}
	if parsed.Video.Codec != "HEVC" || parsed.Video.Resolution != "2160p" || parsed.Video.HDRType != "HDR" || parsed.Video.Name != "HEVC / 2160p / HDR" || parsed.DVMergeEnabled {
		t.Fatalf("unexpected Video=%+v DVMergeEnabled=%v", parsed.Video, parsed.DVMergeEnabled)
	}

	wantAudioLabels := []string{"English DTS-HD Master Audio", "English Dolby Digital Audio", "长译国配"}
	if !reflect.DeepEqual(parsed.AudioLabels, wantAudioLabels) {
		t.Fatalf("AudioLabels = %+v, want %+v", parsed.AudioLabels, wantAudioLabels)
	}
	wantAudioLangs := []string{"English", "English", "Chinese"}
	if !reflect.DeepEqual(parsed.AudioLanguages, wantAudioLangs) {
		t.Fatalf("AudioLanguages = %+v, want %+v", parsed.AudioLanguages, wantAudioLangs)
	}
	wantAudioCodecs := []string{"DTS-HD.MA", "DD", "DTS-HD.MA"}
	if !reflect.DeepEqual(parsed.AudioCodecs, wantAudioCodecs) {
		t.Fatalf("AudioCodecs = %+v, want %+v", parsed.AudioCodecs, wantAudioCodecs)
	}
	wantAudioChannels := []string{"5.1", "5.1", "5.1"}
	if !reflect.DeepEqual(parsed.AudioChannels, wantAudioChannels) {
		t.Fatalf("AudioChannels = %+v, want %+v", parsed.AudioChannels, wantAudioChannels)
	}

	wantSubLabels := []string{
		"English",
		"繁体中文",
		"简体中文",
		"粤语繁体",
		"国配简体特效（对应长译）",
		"简英双语特效（对应原声）",
	}
	if !reflect.DeepEqual(parsed.SubtitleLabels, wantSubLabels) {
		t.Fatalf("SubtitleLabels = %+v, want %+v", parsed.SubtitleLabels, wantSubLabels)
	}
	wantSubLangs := []string{"English", "Chinese", "Chinese", "Chinese", "Chinese", "Chinese"}
	if !reflect.DeepEqual(parsed.SubtitleLanguages, wantSubLangs) {
		t.Fatalf("SubtitleLanguages = %+v, want %+v", parsed.SubtitleLanguages, wantSubLangs)
	}
}

func TestParseSubtitle08xMetadataVariantsAndLabelPreservation(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantLabel string
		wantLang  string
	}{
		{
			name: "tech only dimensions and captions",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         35.64 kbps      1920x1080 / 2137 Captions`,
			wantLabel: "English",
			wantLang:  "English",
		},
		{
			name: "tech only singular caption",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         1.20 kbps       1920x1080 / 1 Caption`,
			wantLabel: "English",
			wantLang:  "English",
		},
		{
			name: "tech only zero dimensions and captions",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         0.00 kbps       0x0 / 0 Captions`,
			wantLabel: "English",
			wantLang:  "English",
		},
		{
			name: "tech only captions and forced captions",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           French          5.12 kbps       1920x1080 / 120 Captions (120 Forced Captions)`,
			wantLabel: "French",
			wantLang:  "French",
		},
		{
			name: "tech only comma formatted captions and forced count",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         120.72 kbps     1920x1080 / 10,202 Captions (1,568 Forced)`,
			wantLabel: "Chinese",
			wantLang:  "Chinese",
		},
		{
			name: "tech only fps and captions",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           German          18.50 kbps      1920x1080 / 23.976 fps / 500 Captions`,
			wantLabel: "German",
			wantLang:  "German",
		},
		{
			name: "tech only no captions",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Spanish         0.10 kbps       1920x1080 / No Captions`,
			wantLabel: "Spanish",
			wantLang:  "Spanish",
		},
		{
			name: "tech only 1080p and captions",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Japanese        12.00 kbps      1080p / 500 Captions`,
			wantLabel: "Japanese",
			wantLang:  "Japanese",
		},
		{
			name: "tech prefix slash custom label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         29.36 kbps      1920x1080 / 1675 Captions / 繁体中文`,
			wantLabel: "繁体中文",
			wantLang:  "Chinese",
		},
		{
			name: "tech prefix forced captions followed by Forced label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         4.50 kbps       1920x1080 / 15 Captions (15 Forced Captions) Forced`,
			wantLabel: "Forced",
			wantLang:  "English",
		},
		{
			name: "tech prefix followed by SDH label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         35.64 kbps      1920x1080 / 2137 Captions SDH`,
			wantLabel: "SDH",
			wantLang:  "English",
		},
		{
			name: "tech prefix dash custom label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         31.19 kbps      1920x1080 / 1675 Captions - 简体中文`,
			wantLabel: "简体中文",
			wantLang:  "Chinese",
		},
		{
			name: "single space after bitrate before tech prefix",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         31.19 kbps 1920x1080 / 1760 Captions 简体中文`,
			wantLabel: "简体中文",
			wantLang:  "Chinese",
		},
		{
			name: "inline subtitle row with bitrate and 0.8x tech prefix",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLE: Chinese / 31.19 kbps / 1920x1080 / 1760 Captions 简体中文`,
			wantLabel: "简体中文",
			wantLang:  "Chinese",
		},
		{
			name: "preserve Forced label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         4.50 kbps       Forced`,
			wantLabel: "Forced",
			wantLang:  "English",
		},
		{
			name: "preserve English (Forced) label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         4.50 kbps       English (Forced)`,
			wantLabel: "English (Forced)",
			wantLang:  "English",
		},
		{
			name: "preserve English (SDH) label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           English         35.64 kbps      English (SDH)`,
			wantLabel: "English (SDH)",
			wantLang:  "English",
		},
		{
			name: "preserve 1080p custom Chinese label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         31.19 kbps      1080p特效字幕`,
			wantLabel: "1080p特效字幕",
			wantLang:  "Chinese",
		},
		{
			name: "preserve slash separated custom label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         31.19 kbps      简体 / 英文`,
			wantLabel: "简体 / 英文",
			wantLang:  "Chinese",
		},
		{
			name: "preserve bracketed custom label",
			raw: `PLAYLIST: 00450.MPLS
SUBTITLES:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Presentation Graphics           Chinese         31.19 kbps      [特效]简体`,
			wantLabel: "[特效]简体",
			wantLang:  "Chinese",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := Parse(tc.raw)
			if err != nil {
				t.Fatalf("Parse returned error: %v", err)
			}
			if !reflect.DeepEqual(parsed.SubtitleLabels, []string{tc.wantLabel}) {
				t.Fatalf("SubtitleLabels = %+v, want [%q]", parsed.SubtitleLabels, tc.wantLabel)
			}
			if !reflect.DeepEqual(parsed.SubtitleLanguages, []string{tc.wantLang}) {
				t.Fatalf("SubtitleLanguages = %+v, want [%q]", parsed.SubtitleLanguages, tc.wantLang)
			}
		})
	}
}

func TestParseAudioDialnormAndPaddedBitrateEdgeCases(t *testing.T) {
	raw := `PLAYLIST: 00450.MPLS
AUDIO:
Codec                           Language        Bitrate         Description
-----                           --------        -------         -----------
Dolby Digital Audio             Chinese         640 kbps        5.1 / 48 kHz /   640 kbps / DN -27dB 长译国配
Dolby Digital Audio             English         640 kbps        5.1 / 48 kHz /   640 kbps /   DN -27dB
DTS-HD Master Audio             English         4036 kbps       5.1 / 48 kHz /  4036 kbps / 24-bit (DTS Core: 5.1 / 48 kHz /  1509 kbps / 24-bit)  DTS:X MA`

	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	wantLabels := []string{"长译国配", "English Dolby Digital Audio", "DTS:X MA"}
	if !reflect.DeepEqual(parsed.AudioLabels, wantLabels) {
		t.Fatalf("AudioLabels = %+v, want %+v", parsed.AudioLabels, wantLabels)
	}
}
