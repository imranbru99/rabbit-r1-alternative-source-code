package qr

import (
	"bytes"
	"strings"
	"testing"
)

func TestCorrection(t *testing.T) {
	// the worked example of the standard: HELLO WORLD, version 1-M
	in := []byte{32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17}
	if got := correction(in, 10); !bytes.Equal(got, []byte{196, 35, 39, 119, 235, 215, 231, 226, 93, 23}) {
		t.Error(got)
	}
}

func TestInfo(t *testing.T) {
	if f := remainder(5, 0x537, 10) ^ 0x5412; f != 0b100000011001110 {
		t.Errorf("%015b", f)
	}
	if v := remainder(7, 0x1f25, 12); v != 0b000111110010010100 {
		t.Errorf("%018b", v)
	}
}

func TestSizes(t *testing.T) {
	for n, size := range map[int]int{1: 21, 14: 21, 15: 25, 62: 33, 122: 45, 213: 57} {
		d, err := Encode(strings.Repeat("x", n))
		if err != nil || len(d) != size {
			t.Errorf("%d bytes: %d %v", n, len(d), err)
		}
	}
	if _, err := Encode(strings.Repeat("x", 214)); err == nil {
		t.Error("accepted too much")
	}
}
