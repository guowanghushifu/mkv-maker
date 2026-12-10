package guiserver

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"unicode/utf16"
)

// defaultLangStrings contains built-in fallback string codes from MakeMKV dstring.h and apdefs.h.
var defaultLangStrings = map[uint32]string{
	1001: "DBG ASSERT: %1 at %2:%3",
	1002: "LIBMKV_TRACE: %1",
	1003: "DEBUG: Code %1 at %2:%3",
	1006: "",
	1011: "%1",
	1012: "%1 %2",
	5009: "Application failed to initialize",
	6001: "MakeMKV",
	6200: "Title",
	6201: "Video",
	6202: "Audio",
	6203: "Subtitles",
	6214: "Attachment",
	6215: "Chapters",
	6216: "Chapter",
}

// ParseLangTable decompresses a zlib-encoded MakeMKV interface language blob
// and decodes its little-endian uint32 header and UTF-16LE string table.
func ParseLangTable(compressed []byte) (map[uint32]string, error) {
	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("open zlib lang stream: %w", err)
	}
	defer zr.Close()

	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("read zlib lang stream: %w", err)
	}
	if len(raw) < 4 {
		return nil, fmt.Errorf("lang data too short: %d bytes", len(raw))
	}

	count := binary.LittleEndian.Uint32(raw[0:4])
	maxHeaderEntries := (uint64(len(raw)) - 4) / 8
	if uint64(count) > maxHeaderEntries {
		return nil, fmt.Errorf("lang header truncated: count=%d exceeds buffer (%d bytes)", count, len(raw))
	}

	n := int(count)
	table := make(map[uint32]string, n)
	var u16s []uint16
	for i := 0; i < n; i++ {
		code := binary.LittleEndian.Uint32(raw[(1+i)*4 : (2+i)*4])
		u32Off := binary.LittleEndian.Uint32(raw[(1+n+i)*4 : (2+n+i)*4])
		byteOff := uint64(u32Off) * 4
		if byteOff >= uint64(len(raw)) {
			continue
		}

		u16s = u16s[:0]
		for p := int(byteOff); p+1 < len(raw); p += 2 {
			v := binary.LittleEndian.Uint16(raw[p : p+2])
			if v == 0 {
				break
			}
			u16s = append(u16s, v)
		}
		table[code] = string(utf16.Decode(u16s))
	}
	return table, nil
}

// LookupString resolves a MakeMKV string code using table first and falling back to built-in defaults.
func LookupString(table map[uint32]string, code uint32) (string, bool) {
	if table != nil {
		if s, ok := table[code]; ok {
			return s, true
		}
	}
	if s, ok := defaultLangStrings[code]; ok {
		return s, true
	}
	return "", false
}
