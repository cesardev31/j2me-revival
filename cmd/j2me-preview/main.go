// Command j2me-preview verifies the platform RGBA presentation path.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/j2me-revival/j2me-revival/api"
	"github.com/j2me-revival/j2me-revival/internal/emulator/bootstrap"
	linuxsdl "github.com/j2me-revival/j2me-revival/internal/platform/linux/sdl"
)

const (
	frameWidth  = 240
	frameHeight = 320
)

func main() {
	duration := flag.Duration("duration", 0, "close automatically after this duration (0 waits for window close)")
	scale := flag.Int("scale", 2, "initial integer window scale")
	jarPath := flag.String("jar", "", "run a user-supplied JAR and display its latest framebuffer")
	demoInput := flag.Bool("demo-input", false, "press Fire once per second during smoke tests")
	flag.Parse()

	var gameFrame api.Frame
	var frameUpdates <-chan api.Frame
	var session *bootstrap.Session
	var audioOutput *linuxsdl.AudioSink
	var executionDone chan error
	executionStopped := false
	presentedUpdates := uint64(0)
	executionContext, cancelExecution := context.WithCancel(context.Background())
	defer cancelExecution()
	title := "j2me-revival | RGBA listo, LCDUI pendiente"
	if *jarPath != "" {
		var audioErr error
		audioOutput, audioErr = linuxsdl.NewAudioSink()
		if audioErr != nil {
			fmt.Fprintln(os.Stderr, "audio desactivado:", audioErr)
		} else {
			defer audioOutput.Close()
		}
		var err error
		if audioOutput != nil {
			session, err = bootstrap.OpenSession(executionContext, *jarPath, 100_000, audioOutput)
		} else {
			session, err = bootstrap.OpenSession(executionContext, *jarPath, 100_000)
		}
		if err != nil {
			fatal(err)
		}
		defer session.Close()
		gameFrame, err = session.Snapshot()
		if err != nil {
			fatal(err)
		}
		frameUpdates = session.Frames()
		title = "j2me-revival | " + session.Name + " | ejecución continua"
		fmt.Fprintf(os.Stderr, "%s: ejecución continua iniciada\n", session.Name)
		executionDone = make(chan error, 1)
		go func() { executionDone <- session.Run(executionContext, 10_000) }()
		defer func() {
			cancelExecution()
			if !executionStopped {
				<-executionDone
			}
			fmt.Fprintf(os.Stderr, "%s: %d frames recibidos, secuencia final %d\n", session.Name, presentedUpdates, gameFrame.Sequence)
			if audioOutput != nil {
				buffers, bytes := audioOutput.Stats()
				fmt.Fprintf(os.Stderr, "%s: %d buffers de audio, %d bytes PCM\n", session.Name, buffers, bytes)
			}
			attempts, decoded, lastError := session.AudioStats()
			fmt.Fprintf(os.Stderr, "%s: %d intentos MIDI, %d decodificados\n", session.Name, attempts, decoded)
			if lastError != "" {
				fmt.Fprintln(os.Stderr, "último error MIDI:", lastError)
			}
		}()
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window, err := linuxsdl.New(title, frameWidth, frameHeight, *scale)
	if err != nil {
		fatal(err)
	}
	defer window.Close()

	started := time.Now()
	lastDemoInput := started
	demoPresses := 0
	ticker := time.NewTicker(time.Second / 30)
	defer ticker.Stop()
	var sequence uint64
	for {
		open, transitions := window.PollInput()
		if !open {
			return
		}
		if session != nil {
			for _, transition := range transitions {
				var inputErr error
				if transition.Pressed {
					inputErr = session.PressKey(transition.Key)
				} else {
					inputErr = session.ReleaseKey(transition.Key)
				}
				if inputErr != nil {
					fmt.Fprintln(os.Stderr, "entrada:", inputErr)
				}
			}
			if *demoInput && demoPresses < 5 && time.Since(lastDemoInput) >= time.Second {
				_ = session.PressKey(api.KeyFire)
				_ = session.ReleaseKey(api.KeyFire)
				lastDemoInput = time.Now()
				demoPresses++
			}
		}
		if *duration > 0 && time.Since(started) >= *duration {
			return
		}
		frame := gameFrame
		if *jarPath == "" {
			frame = diagnosticFrame(sequence)
		} else {
			select {
			case updated := <-frameUpdates:
				gameFrame = updated
				frame = updated
				presentedUpdates++
			case executionErr := <-executionDone:
				executionStopped = true
				if executionErr != nil {
					fmt.Fprintln(os.Stderr, "frontera de ejecución:", executionErr)
				}
			default:
			}
		}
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
