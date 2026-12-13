// Print events the panel pushes (variable auto-upload and touch coordinates).
//
//	go run ./examples/events /dev/ttyUSB0 30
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
	port := "/dev/ttyUSB0"
	if len(os.Args) > 1 {
		port = os.Args[1]
	}
	secs := 10
	if len(os.Args) > 2 {
		secs, _ = strconv.Atoi(os.Args[2])
	}
	t, err := serial.Open(port, 115200)
	if err != nil {
		panic(err)
	}
	d := dwin.New(t)
	defer d.Close()
	if err := d.SetAutoUpload(true); err != nil {
		panic(err)
	}
	fmt.Println("listening; touch the panel")
	deadline := time.Now().Add(time.Duration(secs) * time.Second)
	for time.Now().Before(deadline) {
		events, err := d.PollEvents(100 * time.Millisecond)
		if err != nil {
			panic(err)
		}
		for _, ev := range events {
			if st, x, y, ok := ev.TouchState(); ok {
				fmt.Printf("touch state=%d x=%d y=%d\n", st, x, y)
				continue
			}
			fmt.Printf("VP 0x%04X = %v\n", ev.VP, ev.Words)
		}
	}
}
