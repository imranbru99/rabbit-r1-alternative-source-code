package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // PNG photos are accepted
	"strings"

	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"
)

const (
	maxFile   = 5 << 20
	maxPixels = 25 << 20
	maxSide   = 1600
)

// decoding a large photo needs memory, so only a few run at once
var decoding = make(chan struct{}, 3)

// Media checks an upload by its content and returns what is stored: photo or voice, content type, data.
func Media(b []byte) (string, string, []byte, error) {
	if len(b) > maxFile {
		return "", "", nil, platform.UserError("The file is larger than 5 MB.")
	}
	if t := sound(b); t != "" {
		return "voice", t, b, nil
	}
	if !bytes.HasPrefix(b, []byte("\xff\xd8\xff")) && !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return "", "", nil, platform.UserError("This file is not a JPEG or PNG photo or a sound recording.")
	}
	decoding <- struct{}{}
	defer func() { <-decoding }()
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return "", "", nil, platform.UserError("The photo is damaged and cannot be read.")
	}
	if cfg.Width > maxPixels/cfg.Height {
		return "", "", nil, platform.UserError("The photo has too many pixels.")
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return "", "", nil, platform.UserError("The photo is damaged and cannot be read.")
	}
	// a new file leaves out the place, the camera and everything else hidden in the original
	var out bytes.Buffer
	if err := jpeg.Encode(&out, turn(shrink(img), orientation(b)), &jpeg.Options{Quality: 84}); err != nil {
		return "", "", nil, err
	}
	return "photo", "image/jpeg", out.Bytes(), nil
}

func sound(b []byte) string {
	at := func(i int, s string) bool { return len(b) >= i+len(s) && string(b[i:i+len(s)]) == s }
	switch {
	case at(0, "\x1a\x45\xdf\xa3"):
		return "audio/webm"
	case at(0, "OggS"):
		return "audio/ogg"
	case at(0, "RIFF") && at(8, "WAVE"):
		return "audio/wav"
	case at(4, "ftypM4A") || at(4, "ftypisom") || at(4, "ftypiso5") || at(4, "ftypmp42") || at(4, "ftypmp41"):
		return "audio/mp4"
	case at(0, "ID3"):
		return "audio/mpeg"
	}
	return ""
}

func extension(t string) string {
	return map[string]string{"image/jpeg": "jpg", "audio/webm": "webm", "audio/ogg": "ogg", "audio/wav": "wav", "audio/mp4": "m4a", "audio/mpeg": "mp3"}[t]
}

// shrink averages the pixels of a large photo and puts transparent ones on white.
func shrink(src image.Image) *image.RGBA {
	r := src.Bounds()
	w, h := r.Dx(), r.Dy()
	nw, nh := w, h
	if m := max(w, h); m > maxSide {
		nw, nh = max(1, w*maxSide/m), max(1, h*maxSide/m)
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := range nw {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			var sr, sg, sb, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, ca := src.At(r.Min.X+xx, r.Min.Y+yy).RGBA()
					white := uint64(0xffff - ca)
					sr, sg, sb, n = sr+uint64(cr)+white, sg+uint64(cg)+white, sb+uint64(cb)+white, n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(sr / n >> 8), uint8(sg / n >> 8), uint8(sb / n >> 8), 255})
		}
	}
	return out
}

// orientation reads how the camera was held from the EXIF part of a JPEG file, 1 to 8.
func orientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xff && b[i+1] != 0xda; {
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		end := i + 2 + size
		if size < 2 || end > len(b) {
			break
		}
		if seg := b[i+4 : end]; b[i+1] == 0xe1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) && len(seg) >= 14 {
			t := seg[6:]
			var o binary.ByteOrder = binary.BigEndian
			if strings.HasPrefix(string(t), "II") {
				o = binary.LittleEndian
			}
			at := int(o.Uint32(t[4:]))
			if at < 8 || at+2 > len(t) {
				return 1
			}
			for n, p := int(o.Uint16(t[at:])), at+2; n > 0 && p+12 <= len(t); n, p = n-1, p+12 {
				if o.Uint16(t[p:]) == 0x0112 {
					if v := int(o.Uint16(t[p+8:])); v >= 1 && v <= 8 {
						return v
					}
				}
			}
			return 1
		}
		i = end
	}
	return 1
}

func turn(src *image.RGBA, o int) image.Image {
	if o < 2 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	nw, nh := w, h
	if o >= 5 {
		nw, nh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range h {
		for x := range w {
			nx, ny := x, y
			switch o {
			case 2:
				nx = w - 1 - x
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				ny = h - 1 - y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			out.SetRGBA(nx, ny, src.RGBAAt(x, y))
		}
	}
	return out
}
