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

