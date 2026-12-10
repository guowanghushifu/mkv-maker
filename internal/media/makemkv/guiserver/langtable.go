package guiserver

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf16"
)

// parseLangTable decodes the zlib blob returned by apCallGetInterfaceLanguageData:
// u32 count, u32 codes[count], u32 offsets[count] (in uint32 units), followed by
// NUL-terminated little-endian UTF-16 strings.
func parseLangTable(compressed []byte) (map[uint32]string, error) {
	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	if len(raw) < 4 {
		return nil, errors.New("guiserver: language table too short")
	}
	count := int(binary.LittleEndian.Uint32(raw))
	if count < 0 || len(raw) < (1+2*count)*4 {
		return nil, errors.New("guiserver: language table header truncated")
	}

	table := make(map[uint32]string, count)
	for i := 0; i < count; i++ {
		code := binary.LittleEndian.Uint32(raw[(1+i)*4:])
		offset := int(binary.LittleEndian.Uint32(raw[(1+count+i)*4:])) * 4
		if offset < 0 || offset >= len(raw) {
			continue
		}
		var units []uint16
		for p := offset; p+1 < len(raw); p += 2 {
			v := binary.LittleEndian.Uint16(raw[p:])
			if v == 0 {
				break
			}
			units = append(units, v)
		}
		table[code] = string(utf16.Decode(units))
	}
	return table, nil
}
