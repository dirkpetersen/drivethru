package icon

import (
	"bytes"
	"image/png"
	"testing"
)

func TestICO(t *testing.T) {
	ico := ICO(32, true)
	if len(ico) < 22 || ico[2] != 1 || ico[6] != 32 {
		t.Fatalf("bad header % x", ico[:22])
	}
	if _, err := png.Decode(bytes.NewReader(ico[22:])); err != nil {
		t.Fatal(err)
	}
}
