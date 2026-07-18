// Command j2me-preview verifies the platform RGBA presentation path.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/j2me-revival/j2me-revival/api"
	linuxsdl "github.com/j2me-revival/j2me-revival/internal/platform/linux/sdl"
)

const (
	frameWidth  = 240
	frameHeight = 320
)

func main() {
	duration := flag.Duration("duration", 0, "close automatically after this duration (0 waits for window close)")
	scale := flag.Int("scale", 2, "initial integer window scale")
	flag.Parse()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window, err := linuxsdl.New("j2me-revival | RGBA listo, LCDUI pendiente", frameWidth, frameHeight, *scale)
	if err != nil {
		fatal(err)
	}
	defer window.Close()

	started := time.Now()
	ticker := time.NewTicker(time.Second / 30)
	defer ticker.Stop()
	var sequence uint64
	for window.Poll() {
		if *duration > 0 && time.Since(started) >= *duration {
			return
		}
		frame := diagnosticFrame(sequence)
		if err := window.Present(frame); err != nil {
			fatal(err)
		}
		sequence++
		<-ticker.C
	}
}

func diagnosticFrame(sequence uint64) api.Frame {
	stride := frameWidth * 4
	pixels := make([]byte, stride*frameHeight)
	marker := int(sequence % frameWidth)
	for y := 0; y < frameHeight; y++ {
		for x := 0; x < frameWidth; x++ {
			offset := y*stride + x*4
			checker := byte(24)
			if (x/16+y/16)%2 == 0 {
				checker = 38
			}
			pixels[offset] = checker
			pixels[offset+1] = byte(35 + y*90/frameHeight)
			pixels[offset+2] = byte(55 + x*80/frameWidth)
			pixels[offset+3] = 255
			if x >= marker && x < marker+4 {
				pixels[offset], pixels[offset+1], pixels[offset+2] = 71, 220, 150
			}
		}
	}
	return api.Frame{Width: frameWidth, Height: frameHeight, Stride: stride, Format: api.PixelFormatRGBA8888, Sequence: sequence, Pixels: pixels}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "j2me-preview:", err)
	os.Exit(1)
}
