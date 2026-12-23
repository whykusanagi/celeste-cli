package tui

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/png"
)

// A packed 12 MP Windows screenshot can use four bytes per pixel before
// conversion. The compressed result must meet the normal attachment limit.
const maxClipboardDIBBytes = 48 << 20

func decodeClipboardBytes(ctx context.Context, raw []byte, isPNG bool) (UserImage, error) {
	if err := ctx.Err(); err != nil {
		return UserImage{}, err
	}
	if isPNG {
		// GlobalSize includes allocation padding. Never send bytes following
		// the final PNG chunk to the provider.
		if len(raw) > maxImageBytes || !bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
			return UserImage{}, errClipboardImage
		}
		for off := 8; off+12 <= len(raw); {
			n := binary.BigEndian.Uint32(raw[off:])
			if n > uint32(len(raw)-off-12) {
				break
			}
			end := off + 12 + int(n)
			if string(raw[off+4:off+8]) == "IEND" {
				return decodeUserImage("Clipboard", raw[:end:end])
			}
			off = end
		}
		return UserImage{}, errClipboardImage
	}
	im, err := clipboardDIB(ctx, raw)
	if err != nil {
		return UserImage{}, err
	}
	out := clipboardPNG{ctx: ctx}
	if err := png.Encode(&out, im); err != nil {
		return UserImage{}, err
	}
	return decodeUserImage("Clipboard", out.Bytes())
}

type clipboardPNG struct {
	bytes.Buffer
	ctx context.Context
}

func (w *clipboardPNG) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if len(b) > maxImageBytes-w.Len() {
		return 0, errClipboardImage
	}
	return w.Buffer.Write(b)
}

// CF_DIB starts at BITMAPINFOHEADER, without a BMP file header. Accept
// ordinary true-color screenshots only. Reject palettes, embedded profiles,
// compressed data and unfamiliar channel masks before allocating pixels.
func clipboardDIB(ctx context.Context, raw []byte) (*image.NRGBA, error) {
	if len(raw) < 40 || len(raw) > maxClipboardDIBBytes {
		return nil, errClipboardImage
	}
	le := binary.LittleEndian
	header := int(le.Uint32(raw))
	if (header != 40 && header != 108 && header != 124) || len(raw) < header {
		return nil, errClipboardImage
	}
	if le.Uint16(raw[12:]) != 1 || le.Uint32(raw[32:]) != 0 ||
		(header == 124 && (le.Uint32(raw[112:]) != 0 || le.Uint32(raw[116:]) != 0)) {
		return nil, errClipboardImage
	}
	width := int64(int32(le.Uint32(raw[4:])))
	height := int64(int32(le.Uint32(raw[8:])))
	topDown := height < 0
	if topDown {
		height = -height
	}
	if width <= 0 || height == 0 || width > 12_000_000/height {
		return nil, errClipboardImage
	}
	bits := le.Uint16(raw[14:])
	if bits != 24 && bits != 32 {
		return nil, errClipboardImage
	}
	alpha := false
	switch le.Uint32(raw[16:]) {
	case 0: // BI_RGB: the fourth byte is reserved, not alpha.
	case 3: // BI_BITFIELDS: RGB masks follow a 40-byte header or are in V4/V5.
		if bits != 32 || len(raw) < 52 || le.Uint32(raw[40:]) != 0xff0000 || le.Uint32(raw[44:]) != 0xff00 || le.Uint32(raw[48:]) != 0xff {
			return nil, errClipboardImage
		}
		if header == 40 {
			header += 12
		} else if mask := le.Uint32(raw[52:]); mask != 0 {
			if mask != 0xff000000 {
				return nil, errClipboardImage
			}
			alpha = true
		}
	default:
		return nil, errClipboardImage
	}
	w, h, step := int(width), int(height), int(bits/8)
	stride := (w*step + 3) &^ 3
	if stride*h > len(raw)-header {
		return nil, errClipboardImage
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source := y
		if !topDown {
			source = h - 1 - y
		}
		row := raw[header+source*stride:]
		dst := im.Pix[y*im.Stride:]
		for x := 0; x < w; x++ {
			i, j := x*step, x*4
			dst[j], dst[j+1], dst[j+2], dst[j+3] = row[i+2], row[i+1], row[i], 255
			if alpha {
				dst[j+3] = row[i+3]
			}
		}
	}
	return im, nil
}
