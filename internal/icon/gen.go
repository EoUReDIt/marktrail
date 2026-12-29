//go:build ignore

// gen-icon regenerates marktrail.ico from the Elyx tray icon design.
//
// The icon is designed in Elyx (design/icon/icon.elyx) and rendered to PNG at
// 16, 32, 48 and 256 px. This tool packs those PNGs into one multi-size .ico
// (PNG-compressed entries, supported by Windows Vista and later).
//
// Regenerate the PNGs, then the ICO:
//
//	elyx render design/icon/icon.elyx --no-annotations --max-size 16  -o design/icon/icon-16.png
//	elyx render design/icon/icon.elyx --no-annotations --max-size 32  -o design/icon/icon-32.png
//	elyx render design/icon/icon.elyx --no-annotations --max-size 48  -o design/icon/icon-48.png
//	elyx render design/icon/icon.elyx --no-annotations --max-size 256 -o design/icon/icon-256.png
//	cd internal/icon && go run gen.go
//
// The fixed format: ICONDIR (6 bytes: reserved=0, type=1, count) followed by
// one 16-byte ICONDIRENTRY per image and then the PNG payloads.
package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
)

func main() {
	sizes := []int{16, 32, 48, 256}
	var payloads [][]byte
	for _, s := range sizes {
		p := filepath.Join("..", "..", "design", "icon", "icon-"+itoa(s)+".png")
		b, err := os.ReadFile(p)
		if err != nil {
			panic(err)
		}
		payloads = append(payloads, b)
	}

	var ico bytes.Buffer
	// ICONDIR: reserved (2), type=1 icon (2), image count (2).
	ico.Write([]byte{0, 0, 1, 0})
	binary.Write(&ico, binary.LittleEndian, uint16(len(sizes)))

	offset := uint32(6 + 16*len(sizes))
	for i, s := range sizes {
		dim := byte(s)
		if s >= 256 {
			dim = 0 // 0 means 256 in an ICONDIRENTRY
		}
		ico.WriteByte(dim) // width
		ico.WriteByte(dim) // height
		ico.WriteByte(0)   // color count (0 = true color)
		ico.WriteByte(0)   // reserved
		binary.Write(&ico, binary.LittleEndian, uint16(1))
		binary.Write(&ico, binary.LittleEndian, uint16(32))
		binary.Write(&ico, binary.LittleEndian, uint32(len(payloads[i])))
		binary.Write(&ico, binary.LittleEndian, offset)
		offset += uint32(len(payloads[i]))
	}
	for _, p := range payloads {
		ico.Write(p)
	}

	if err := os.WriteFile("marktrail.ico", ico.Bytes(), 0o644); err != nil {
		panic(err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}
