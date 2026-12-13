//go:build ignore

// Build the demo project into out/DWIN_SET and optionally an SD-card image.
//
//	go run demo/build.go
//	go run demo/build.go --image --size 64
//	go run demo/build.go --port COM3
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/softovick/dwin-go/dwin"
	"github.com/softovick/dwin-go/dwin/adv"
	"github.com/softovick/dwin-go/dwin/serial"
)

func main() {
	project := flag.String("project", "demo/project.yaml", "project file")
	out := flag.String("out", "out", "output folder")
	image := flag.Bool("image", false, "also write out/firmware.img")
	size := flag.Int("size", 64, "image size in MiB")
	port := flag.String("port", "", "upload to this serial port after building")
	flag.Parse()

	p, err := adv.LoadProject(*project)
	if err != nil {
		fatal(err)
	}
	paths, err := adv.WriteDWINSet(p, filepath.Join(*out, "DWIN_SET"))
	if err != nil {
		fatal(err)
	}
	for _, path := range paths {
		fmt.Println(path)
	}
	if *image {
		img := filepath.Join(*out, "firmware.img")
		if err := adv.ImageFromDWINSet(filepath.Join(*out, "DWIN_SET"), img, *size); err != nil {
			fatal(err)
		}
		fmt.Println(img)
	}
	if *port != "" {
		t, err := serial.Open(*port, 115200)
		if err != nil {
			fatal(err)
		}
		d := dwin.New(t)
		defer d.Close()
		d.Timeout, d.Retries = time.Second, 3
		if _, err := adv.UploadWithProgress(d, p, dwin.DefaultDelayMS,
			func(done, total int) { fmt.Printf("\r%d/%d", done, total) }); err != nil {
			fatal(err)
		}
		fmt.Println("\nuploaded and reset")
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
