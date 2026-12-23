package tui

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func testClipboardDIB(w, h int32, bits uint16, header int) []byte {
	stride := (int(w)*int(bits/8) + 3) &^ 3
	rows := int(h)
	if rows < 0 {
		rows = -rows
	}
	raw := make([]byte, header+rows*stride)
	le := binary.LittleEndian
	le.PutUint32(raw, uint32(header))
	le.PutUint32(raw[4:], uint32(w))
	le.PutUint32(raw[8:], uint32(h))
	le.PutUint16(raw[12:], 1)
	le.PutUint16(raw[14:], bits)
	return raw
}

func TestClipboardDIB(t *testing.T) {
	raw := testClipboardDIB(1, 2, 24, 40)
	copy(raw[40:], []byte{255, 0, 0, 12, 0, 0, 255, 34})
	im, err := decodeClipboardBytes(t.Context(), raw, false)
	require.NoError(t, err)
	require.Equal(t, "Clipboard", im.Name)
	require.Equal(t, "png", im.Format)
	decoded, err := png.Decode(bytes.NewReader(im.Data))
	require.NoError(t, err)
	require.Equal(t, color.RGBA{255, 0, 0, 255}, decoded.At(0, 0))
	require.Equal(t, color.RGBA{0, 0, 255, 255}, decoded.At(0, 1))

	raw = testClipboardDIB(1, -2, 32, 40)
	copy(raw[40:], []byte{1, 2, 3, 0, 4, 5, 6, 0})
	bmp, err := clipboardDIB(t.Context(), raw)
	require.NoError(t, err)
	require.Equal(t, color.NRGBA{3, 2, 1, 255}, bmp.NRGBAAt(0, 0))
	require.Equal(t, color.NRGBA{6, 5, 4, 255}, bmp.NRGBAAt(0, 1))

	raw = testClipboardDIB(1, -1, 32, 124)
	le := binary.LittleEndian
	le.PutUint32(raw[16:], 3)
	le.PutUint32(raw[40:], 0xff0000)
	le.PutUint32(raw[44:], 0xff00)
	le.PutUint32(raw[48:], 0xff)
	le.PutUint32(raw[52:], 0xff000000)
	copy(raw[124:], []byte{1, 2, 3, 127})
	bmp, err = clipboardDIB(t.Context(), raw)
	require.NoError(t, err)
	require.Equal(t, color.NRGBA{3, 2, 1, 127}, bmp.NRGBAAt(0, 0))
}

func TestClipboardRejectsMalformedDIB(t *testing.T) {
	for name, change := range map[string]struct {
		offset int
		value  uint32
	}{
		"header": {0, 0xffffffff}, "negative width": {4, 0xffffffff},
		"height overflow": {8, 1 << 31}, "pixels": {4, 12_000_001},
		"planes": {12, 32<<16 | 2}, "palette": {32, 1}, "bits": {12, 8<<16 | 1},
		"compression": {16, 1}, "missing masks": {16, 3}, "embedded profile": {112, 124},
	} {
		t.Run(name, func(t *testing.T) {
			raw := testClipboardDIB(1, 1, 32, 124)
			binary.LittleEndian.PutUint32(raw[change.offset:], change.value)
			_, err := decodeClipboardBytes(t.Context(), raw, false)
			require.ErrorIs(t, err, errClipboardImage)
		})
	}
	raw := testClipboardDIB(2, 2, 24, 40)
	for i := range len(raw) {
		_, err := clipboardDIB(t.Context(), raw[:i])
		require.ErrorIs(t, err, errClipboardImage)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := decodeClipboardBytes(ctx, raw, false)
	require.ErrorIs(t, err, context.Canceled)
}

func TestClipboardPNG(t *testing.T) {
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	want := bytes.Clone(raw.Bytes())
	raw.WriteString("allocation padding")
	im, err := decodeClipboardBytes(t.Context(), raw.Bytes(), true)
	require.NoError(t, err)
	require.Equal(t, want, im.Data)
	for _, malformed := range [][]byte{nil, []byte("not PNG"), want[:len(want)-1]} {
		_, err = decodeClipboardBytes(t.Context(), malformed, true)
		require.ErrorIs(t, err, errClipboardImage)
	}
	binary.BigEndian.PutUint32(want[8:], 0xffffffff)
	_, err = decodeClipboardBytes(t.Context(), want, true)
	require.ErrorIs(t, err, errClipboardImage)
}
