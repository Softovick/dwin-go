// Command dwin is the Go utility for DWIN DGUS II panels.
//
//	dwin info                          firmware, panel size, page, backlight
//	dwin read 0x1000 4                 read words
//	dwin write 0x1000 1 0x2a           write words
//	dwin text 0x1020 "hello"           write an ASCII string
//	dwin page [N]                      show or switch page
//	dwin events 10                     print pushed frames for 10 s
//	dwin brightness [0-100]
//	dwin reset
//	dwin backup OUTDIR                 dump external flash slots 16..63
//	dwin flash-read SLOT OFFSET N OUT   read flash range
//	dwin upload SLOT FILE              write a file into its flash slot
//	dwin build PROJECT.yaml OUTDIR     compile a declarative project
//	dwin push PROJECT.yaml             compile and upload over UART
//	dwin disk DWIN_SET OUT.img         pack a DWIN_SET folder into a FAT32 image
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/softovick/dwin-go/dwin"
	"github.com/softovick/dwin-go/dwin/adv"
	"github.com/softovick/dwin-go/dwin/serial"
)

const usageText = `dwin - talk to a DWIN DGUS II panel over serial

usage: dwin [flags] <command> [args]

flags (before the command):
  -port auto     serial port, or "auto" to probe the host ($DWIN_PORT overrides auto)
  -baud 115200   baud rate
  -crc           frames carry a CRC16 (panel must be configured the same way)
  -notice 250    page shown while flashing, 0 disables it
  -screen WxH    build for a panel of that canvas size; the YAML coordinates are the
                 design space, e.g. -screen 800x480

panel commands:
  info                       version, resolution, page, backlight, config
  read <vp> [words]          read variables, e.g. read 0x5010 4
  write <vp> <v> [v...]      write variables, e.g. write 0x5010 1234
  text <vp> <string>         write a CP1251 string with a terminator
  page <n>                   switch page
  events [seconds]           print touch/key events for a while
  brightness [0-100]         read or set the backlight
  reset                      restart the panel
  backup <file>              save the variables area (0x0000-0xFFFF)
  upload <slot> <file>       write one flash slot, e.g. upload 32 bg.icl
  flash-read <slot> <n>      dump n bytes of a flash slot

firmware commands (no panel needed for "build"):
  build <project.yaml> <out>       compile a declarative project into <out>/DWIN_SET
  push  <project.yaml> [port]      build only when the version differs, then flash
  disk <DWIN_SET> <out.img> [--size MiB] [--with-cfg]
                                   pack a built folder into an SD-card FAT32 image;
                                   T5LCFG.CFG is skipped unless --with-cfg

examples:
  dwin info                                   # works on any panel, port autodetected
  dwin -port COM3 read 0x5010 2
  dwin write 0x5010 777
  dwin build example.yaml /tmp/out && dwin push example.yaml
  dwin push example.yaml /dev/ttyUSB1 -notice 0
`

// -notice is honoured by "push" only; the flag list above matches the flag package.
// loadProject honours -screen: the YAML coordinates are the design space and the panel
// gets a scaled copy of the same layout.
func loadProject(path, screen string) (*adv.Project, error) {
	if screen == "" {
		return adv.LoadProject(path)
	}
	w, h, err := parseScreen(screen)
	if err != nil {
		return nil, err
	}
	return adv.LoadProjectScreen(path, w, h)
}

func parseScreen(s string) (int, int, error) {
	left, right, ok := strings.Cut(strings.ToLower(strings.TrimSpace(s)), "x")
	if !ok {
		return 0, 0, fmt.Errorf("screen %q: want WxH, e.g. 800x480", s)
	}
	w, err := strconv.Atoi(strings.TrimSpace(left))
	if err != nil {
		return 0, 0, fmt.Errorf("screen %q: %w", s, err)
	}
	h, err := strconv.Atoi(strings.TrimSpace(right))
	if err != nil {
		return 0, 0, fmt.Errorf("screen %q: %w", s, err)
	}
	if w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("screen %q: want positive W and H", s)
	}
	return w, h, nil
}

func usage() {
	fmt.Fprint(os.Stderr, usageText)
	os.Exit(2)
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func num(s string) int {
	n, err := strconv.ParseInt(s, 0, 64)
	must(err)
	return int(n)
}

// diskCommand handles `dwin disk DWIN_SET out.img [--size MiB]`; --size may trail the
// paths, which the flag package would otherwise leave unparsed.
func diskCommand(args []string) {
	var paths []string
	size := 64
	label := "DWIN"
	includeCfg := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := ""
		if name, v, ok := strings.Cut(arg, "="); ok {
			arg, value = name, v
		}
		switch arg {
		case "--size", "-size":
			if value == "" {
				i++
				if i >= len(args) {
					must(fmt.Errorf("--size needs a value"))
				}
				value = args[i]
			}
			size = num(value)
		case "--with-cfg":
			includeCfg = true
		case "--label", "-label":
			if value == "" {
				i++
				if i >= len(args) {
					must(fmt.Errorf("--label needs a value"))
				}
				value = args[i]
			}
			label = value
		default:
			paths = append(paths, args[i])
		}
	}
	if len(paths) < 2 {
		usage()
	}
	files := map[string][]byte{}
	entries, err := os.ReadDir(paths[0])
	must(err)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(paths[0], entry.Name()))
		must(err)
		if entry.Name() == "T5LCFG.CFG" && !includeCfg {
			continue
		}
		files[entry.Name()] = data
	}
	must(adv.MakeImage(paths[1], files, size, label))
	st, err := os.Stat(paths[1])
	must(err)
	fmt.Printf("%s  %d files, %d MiB\n", paths[1], len(files), st.Size()/(1024*1024))
}

// openPort accepts a port name, or "" / "auto" to probe the host once.
func openPort(name string, baud int) (*serial.Transport, error) {
	if name == "" || name == "auto" {
		found, err := serial.FindOrFail(baud)
		if err != nil {
			return nil, err
		}
		name = found
	}
	return serial.Open(name, baud)
}

func main() {
	port := flag.String("port", "auto", "serial port, or auto to probe the host")
	baud := flag.Int("baud", 115200, "baud rate")
	crc := flag.Bool("crc", false, "frames carry a CRC16")
	notice := flag.Int("notice", 250, "page shown while flashing (0 = off)")
	screen := flag.String("screen", "",
		"build for a panel of this canvas size, e.g. 800x480 (the YAML is the design space)")
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 {
		usage()
	}
	cmd := args[0]
	rest := args[1:]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Print(usageText)
		return
	}

	// Commands that never touch the panel.
	if cmd == "disk" {
		diskCommand(rest)
		return
	}
	switch cmd {
	case "build", "push":
		if len(rest) < 1 {
			usage()
		}
		project, err := loadProject(rest[0], *screen)
		must(err)
		if cmd == "build" {
			out := "out"
			if len(rest) > 1 {
				out = rest[1]
			}
			// same layout as the Python compiler: <out>/DWIN_SET + <out>/lang.json
			paths, err := adv.WriteDWINSet(project, filepath.Join(out, "DWIN_SET"))
			must(err)
			for _, p := range paths {
				st, _ := os.Stat(p)
				fmt.Printf("%-24s %8d bytes\n", st.Name(), st.Size())
			}
			return
		}
		t, err := openPort(*port, *baud)
		must(err)
		d := dwin.New(t)
		defer d.Close()
		kept, err := adv.Upload(d, project, dwin.DefaultDelayMS)
		must(err)
		fmt.Println("uploaded and reset")
		if len(kept) > 0 {
			fmt.Println("written before the notice page:", kept)
		}
		return
	}

	t, err := openPort(*port, *baud)
	must(err)
	d := dwin.New(t)
	defer d.Close()
	d.CRC = *crc
	d.Timeout = time.Second

	switch cmd {
	case "info":
		v, err := d.Version()
		must(err)
		w, h, err := d.Resolution()
		must(err)
		page, err := d.Page()
		must(err)
		b, err := d.Brightness()
		must(err)
		fmt.Printf("GUI V%02X  OS V%02X  CTP V%02X\n", v.GUI, v.OS, v.CTP)
		fmt.Printf("panel %dx%d, page %d, backlight %d%%\n", w, h, page, b)
	case "read":
		if len(rest) < 1 {
			usage()
		}
		n := 1
		if len(rest) > 1 {
			n = num(rest[1])
		}
		words, err := d.ReadVP(uint16(num(rest[0])), n)
		must(err)
		for _, w := range words {
			fmt.Printf("0x%04X ", w)
		}
		fmt.Println()
	case "write":
		if len(rest) < 2 {
			usage()
		}
		vp := uint16(num(rest[0]))
		words := make([]uint16, 0, len(rest)-1)
		for _, s := range rest[1:] {
			words = append(words, uint16(num(s)))
		}
		must(d.WriteVP(vp, words))
		fmt.Println("ok")
	case "text":
		if len(rest) < 2 {
			usage()
		}
		must(d.WriteBytes(uint16(num(rest[0])), []byte(rest[1])))
		fmt.Println("ok")
	case "page":
		if len(rest) == 0 {
			p, err := d.Page()
			must(err)
			fmt.Println(p)
			return
		}
		must(d.SetPage(uint16(num(rest[0]))))
		p, err := d.Page()
		must(err)
		fmt.Printf("page -> %d\n", p)
	case "events":
		secs := 5
		if len(rest) > 0 {
			secs = num(rest[0])
		}
		deadline := time.Now().Add(time.Duration(secs) * time.Second)
		for time.Now().Before(deadline) {
			events, err := d.PollEvents(200 * time.Millisecond)
			must(err)
			for _, ev := range events {
				fmt.Println(ev)
			}
		}
	case "brightness":
		if len(rest) == 0 {
			b, err := d.Brightness()
			must(err)
			fmt.Println(b)
			return
		}
		must(d.SetBrightness(uint8(num(rest[0]))))
		b, err := d.Brightness()
		must(err)
		fmt.Printf("backlight -> %d%%\n", b)
	case "reset":
		must(d.Reset())
		fmt.Println("reset sent")
	case "backup":
		if len(rest) < 1 {
			usage()
		}
		paths, err := d.BackupFlash(rest[0], 16, 64)
		must(err)
		for _, p := range paths {
			fmt.Println(p)
		}
	case "flash-read":
		if len(rest) < 4 {
			usage()
		}
		data, err := d.FlashRead(num(rest[0]), num(rest[1]), num(rest[2]))
		must(err)
		must(os.WriteFile(rest[3], data, 0o644))
		fmt.Printf("%d bytes -> %s\n", len(data), rest[3])
	case "upload":
		if len(rest) < 2 {
			usage()
		}
		data, err := os.ReadFile(rest[1])
		must(err)
		var page, progress *uint16
		if *notice > 0 {
			np, vp := uint16(*notice), uint16(0x5F00)
			page, progress = &np, &vp
		}
		_, err = d.UploadFiles([]dwin.SlotData{{Slot: num(rest[0]), Data: data}},
			dwin.DefaultDelayMS, page, progress, nil)
		must(err)
		must(d.EndUpdate())
		fmt.Println("uploaded and reset")
	default:
		usage()
	}
}
