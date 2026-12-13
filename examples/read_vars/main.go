// Read and write variable memory on a live panel.
//
//	go run ./examples/read_vars /dev/ttyUSB0
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/softovick/dwin-go/dwin"
	"github.com/softovick/dwin-go/dwin/serial"
)

func main() {
	port := "/dev/ttyUSB0"
	if len(os.Args) > 1 {
		port = os.Args[1]
	}
	t, err := serial.Open(port, 115200)
	if err != nil {
		panic(err)
	}
	d := dwin.New(t)
	defer d.Close()

	v, _ := d.Version()
	w, h, _ := d.Resolution()
	fmt.Printf("GUI V%02X OS V%02X CTP V%02X, panel %dx%d\n", v.GUI, v.OS, v.CTP, w, h)

	const scratch = 0x5100
	if err := d.WriteVP(scratch, []uint16{0x1234}); err != nil {
		panic(err)
	}
	words, err := d.ReadVP(scratch, 1)
	if err != nil {
		panic(err)
	}
	fmt.Printf("VP 0x%04X = 0x%04X\n", scratch, words[0])

	if err := d.WriteBytes(scratch, []byte("HELLO")); err != nil {
		panic(err)
	}
	raw, _ := d.ReadBytes(scratch, 5)
	fmt.Printf("text: %q\n", string(raw))

	if err := d.SetBrightness(60); err != nil {
		panic(err)
	}
	time.Sleep(300 * time.Millisecond)
	if b, err := d.Brightness(); err == nil {
		fmt.Printf("backlight: %d%%\n", b)
	}
}
