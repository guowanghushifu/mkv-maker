package guiserver

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"sort"
	"testing"
	"unicode/utf16"
)

func buildTestLangBlob(entries map[uint32]string) []byte {
	codes := make([]uint32, 0, len(entries))
	for c := range entries {
		codes = append(codes, c)
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })

	count := len(codes)
	headerBytes := (1 + 2*count) * 4
	raw := make([]byte, headerBytes)
	binary.LittleEndian.PutUint32(raw[0:4], uint32(count))

	for i, code := range codes {
		// Align each string offset to a 4-byte uint32 boundary.
		for len(raw)%4 != 0 {
			raw = append(raw, 0)
		}
		u32Off := uint32(len(raw) / 4)
		binary.LittleEndian.PutUint32(raw[(1+i)*4:(2+i)*4], code)
		binary.LittleEndian.PutUint32(raw[(1+count+i)*4:(2+count+i)*4], u32Off)

		u16s := utf16.Encode([]rune(entries[code]))
		u16s = append(u16s, 0)
		for _, v := range u16s {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], v)
			raw = append(raw, b[:]...)
		}
	}

	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return compressed.Bytes()
}

func TestParseLangTableAndLookupString(t *testing.T) {
	blob := buildTestLangBlob(map[uint32]string{
		6200: "Title",
		6201: "Video",
		6202: "Audio",
		6203: "Subtitles",
		9001: "简体字幕 🎬",
	})

	table, err := ParseLangTable(blob)
	if err != nil {
		t.Fatalf("ParseLangTable error: %v", err)
	}

	for code, want := range map[uint32]string{
		6200: "Title",
		6201: "Video",
		6202: "Audio",
		6203: "Subtitles",
		9001: "简体字幕 🎬",
	} {
		got, ok := LookupString(table, code)
		if !ok || got != want {
			t.Fatalf("LookupString(%d) = (%q, %v), want (%q, true)", code, got, ok, want)
		}
	}

	// Table takes precedence over default fallback.
	customTable := map[uint32]string{6001: "CustomMakeMKV"}
	if got, ok := LookupString(customTable, 6001); !ok || got != "CustomMakeMKV" {
		t.Fatalf("expected table override for 6001, got (%q, %v)", got, ok)
	}

	// Fallback works when code is absent from table.
	if got, ok := LookupString(map[uint32]string{}, 5009); !ok || got != "Application failed to initialize" {
		t.Fatalf("expected fallback for 5009, got (%q, %v)", got, ok)
	}

	// Missing code returns false.
	if got, ok := LookupString(table, 99999); ok || got != "" {
		t.Fatalf("expected missing code to return empty/false, got (%q, %v)", got, ok)
	}
}

func TestParseLangTableErrors(t *testing.T) {
	if _, err := ParseLangTable([]byte("not-zlib")); err == nil {
		t.Fatal("expected error for invalid zlib stream")
	}

	var shortBuf bytes.Buffer
	zw := zlib.NewWriter(&shortBuf)
	_, _ = zw.Write([]byte{1, 2})
	_ = zw.Close()
	if _, err := ParseLangTable(shortBuf.Bytes()); err == nil {
		t.Fatal("expected error for <4B decompressed payload")
	}

	var truncBuf bytes.Buffer
	zw2 := zlib.NewWriter(&truncBuf)
	var hdr [4]byte
	binary.LittleEndian.PutUint32(hdr[:], 100)
	_, _ = zw2.Write(hdr[:])
	_ = zw2.Close()
	if _, err := ParseLangTable(truncBuf.Bytes()); err == nil {
		t.Fatal("expected error for truncated header count")
	}
}
