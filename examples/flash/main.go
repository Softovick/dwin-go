// Back up the panel's image libraries, or write one file into its flash slot.
//
//	go run ./examples/flash backup /dev/ttyUSB0 out/
//	go run ./examples/flash upload /dev/ttyUSB0 32 32_background.icl
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/softovick/dwin-go/dwin"
	"github.com/softovick/dwin-go/dwin/serial"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Println("usage: flash backup|upload PORT [SLOT FILE] [OUTDIR]")
		os.Exit(2)
	}
	cmd, port := os.Args[1], os.Args[2]
	t, err := serial.Open(port, 115200)
	if err != nil {
		panic(err)
	}
	d := dwin.New(t)
	defer d.Close()
	d.Timeout = 1500 * time.Millisecond

	switch cmd {
	case "backup":
		out := "flash_backup"
		if len(os.Args) > 3 {
			out = os.Args[3]
		}
		paths, err := d.BackupFlash(out, 16, 64)
		if err != nil {
			panic(err)
		}
		for _, p := range paths {
			fmt.Println(p)
		}
	case "upload":
		slot, _ := strconv.Atoi(os.Args[3])
		data, err := os.ReadFile(os.Args[4])
		if err != nil {
			panic(err)
		}
		// Notice page 250 keeps the panel usability warning visible while writing.
		page, progress := uint16(250), uint16(0x5F00)
		if _, err := d.UploadFiles([]dwin.SlotData{{Slot: slot, Data: data}},
			dwin.DefaultDelayMS, &page, &progress, nil); err != nil {
			panic(err)
		}
		if err := d.EndUpdate(); err != nil {
			panic(err)
		}
		fmt.Println("uploaded and reset")
	default:
		fmt.Println("unknown command", cmd)
		os.Exit(2)
	}
}
