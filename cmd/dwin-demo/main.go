// Command dwin-demo drives the bilingual demo firmware (demo/project.yaml).
//
// It is the packaged runtime: no Python, no YAML - just the display on a serial port and
// the lang.json the builder emits next to DWIN_SET.
//
//	dwin-demo --port /dev/ttyUSB0 --lang ru
//	dwin-demo --port COM3 --lang-file lang.json
package main

import (
	"embed"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/softovick/dwin-go/dwin"
	"github.com/softovick/dwin-go/dwin/serial"
)

const (
	vpKey   = 0x6500 // key code from the language buttons
	vpValue = 0x6510
	vpBar   = 0x6520
	vpPct   = 0x6530
	// system rows on page 3, filled once at start-up; 0x65F0 is the version word the
	// page prints, so nothing else may write there
	vpGUI, vpScreen, vpHost, vpUptime = 0x6550, 0x6570, 0x6590, 0x65D0
	words                             = 40 // language blocks are vp_words wide in the project file
	rowWords                          = 16 // system rows sit 0x20 bytes apart
)

// started marks process start, the uptime fallback on platforms without /proc.
var started = time.Now()

// embedded holds the firmware and the manifest of the build this binary belongs to:
// `dwin-demo` alone is enough to drive and update a panel, no side files required.
//
//go:embed embed
var embedded embed.FS

// vpNetRows are the system-page rows that carry one line per network interface.
var vpNetRows = []uint16{0x6610, 0x6630, 0x6650}

type langFile struct {
	Default string                       `json:"default"`
	VPs     map[string]uint16            `json:"vps"`
	Langs   map[string]map[string]string `json:"languages"`
	// firmware manifest: the runtime flashes the panel when these differ from flash
	Version          int   `json:"version"`
	VersionVP        int   `json:"version_vp"`
	NoticePage       *int  `json:"notice_page"`
	NoticeProgressVP int   `json:"notice_progress_vp"`
	KeepSlots        []int `json:"keep_slots"`
	// the canvas the firmware draws; a panel of another size is refused (see sizeGuard)
	Screen []int `json:"screen"`
}

// slotOf maps a DWIN_SET file name to its flash slot, 0 when the file is not flashed.
func slotOf(name string) uint16 {
	switch name {
	case "13_touch.bin":
		return 13
	case "14_display.bin":
		return 14
	case "22_init.bin":
		return 22
	}
	base := strings.TrimSuffix(name, filepath.Ext(name))
	for _, suffix := range []string{"_font", "_background", "_icons"} {
		if id, ok := strings.CutSuffix(base, suffix); ok {
			if n, err := strconv.Atoi(id); err == nil {
				return uint16(n)
			}
		}
	}
	return 0 // T5LCFG.CFG cannot be written over UART, unknown names are skipped
}

// firmwareDir finds DWIN_SET next to lang.json, next to the executable, or one level up
// from it (a portable dist/ keeps the binaries in the same folder as the firmware).
// firmwareFiles returns the slot payloads: DWIN_SET next to the manifest, next to the
// executable or in the packaged share dir when present, otherwise the copy embedded at
// build time. keep lists slots that must not be rewritten.
func firmwareFiles(dir string, keep map[int]bool) ([]dwin.SlotData, error) {
	// The default is the copy embedded at build time: a packaged binary always runs the
	// firmware it shipped with. An external folder is used only when asked for.
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("firmware dir %s: not a directory", dir)
		}
		return readFirmwareDir(dir, keep)
	}
	if entries, err := embedded.ReadDir("embed"); err == nil {
		var items []dwin.SlotData
		for _, entry := range entries {
			slot := slotOf(entry.Name())
			if entry.IsDir() || slot == 0 || keep[int(slot)] {
				continue
			}
			data, err := embedded.ReadFile("embed/" + entry.Name())
			if err != nil {
				return nil, err
			}
			items = append(items, dwin.SlotData{Slot: int(slot), Data: data})
		}
		if len(items) > 0 {
			return items, nil
		}
	}
	for _, candidate := range []string{filepath.Join("out", "DWIN_SET"), "DWIN_SET"} {
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return readFirmwareDir(candidate, keep)
		}
	}
	return nil, fmt.Errorf("nothing embedded: build the demo first (go run demo/build.go)")
}

func readFirmwareDir(dir string, keep map[int]bool) ([]dwin.SlotData, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var items []dwin.SlotData
	for _, entry := range entries {
		slot := slotOf(entry.Name())
		if entry.IsDir() || slot == 0 || keep[int(slot)] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		items = append(items, dwin.SlotData{Slot: int(slot), Data: data})
	}
	return items, nil
}

// panelSize is the panel's canvas as WxH, 0x0 when it cannot be read.
func panelSize(d *dwin.Display) [2]int {
	w, h, err := d.Resolution()
	if err != nil {
		return [2]int{}
	}
	return [2]int{int(w), int(h)}
}

// sizeMatches compares the manifest canvas with the panel, ignoring the orientation:
// an 800x480 panel and a 480x800 canvas are the same glass driven in different directions.
func sizeMatches(d *dwin.Display, want []int) (bool, error) {
	if len(want) != 2 || want[0] == 0 || want[1] == 0 {
		return true, nil // no size in the manifest: nothing to compare
	}
	w, h, err := d.Resolution()
	if err != nil {
		return false, err
	}
	have := []int{int(w), int(h)}
	win := []int{want[0], want[1]}
	sort.Ints(have)
	sort.Ints(win)
	return have[0] == win[0] && have[1] == win[1], nil
}

// flashIfOutdated compares the firmware version in flash with the one this build ships
// (lang.json) and uploads DWIN_SET when they differ. dryRun only reports.
func flashIfOutdated(d *dwin.Display, lf langFile, firmwareDir string, dryRun, force bool) error {
	if lf.VersionVP == 0 || lf.Version == 0 {
		return nil // no manifest: nothing to compare against
	}
	have, err := d.ReadVP(uint16(lf.VersionVP), 1)
	if err != nil {
		return fmt.Errorf("read panel version: %w", err)
	}
	ok, err := sizeMatches(d, lf.Screen)
	if err != nil {
		return fmt.Errorf("read panel size: %w", err)
	}
	if !ok && !force {
		// a 480x320 page on an 800x480 panel draws in a corner; nothing is broken, but
		// the result is wrong, so say what to build instead of flashing
		w, h := panelSize(d)[0], panelSize(d)[1]
		fmt.Printf("panel is %dx%d, this firmware draws %dx%d: not flashing "+
			"(build with `dwin -screen %dx%d build ...`, or pass --force-update)\n",
			w, h, lf.Screen[0], lf.Screen[1], w, h)
		return nil
	}
	switch {
	case force:
		// --force-update: flash even when the versions match or the panel is newer
	case int(have[0]) == lf.Version:
		return nil
	case int(have[0]) > lf.Version:
		// an older build must not downgrade a newer panel
		fmt.Printf("panel runs firmware %d, newer than this build (%d): not flashing\n",
			have[0], lf.Version)
		return nil
	}
	keep := map[int]bool{}
	if lf.NoticePage != nil {
		for _, slot := range lf.KeepSlots {
			keep[slot] = true // the notice page is drawn with these libraries
		}
	}
	items, err := firmwareFiles(firmwareDir, nil)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return fmt.Errorf("nothing to upload: the firmware has no flashable slots")
	}
	// Kept slots go in before the notice page comes up: on a panel that has never run
	// this project they hold the previous project's font, which renders Cyrillic as
	// boxes, and rewriting them under the notice page would erase its own title.
	var pre, rest []dwin.SlotData
	for _, it := range items {
		if keep[it.Slot] {
			pre = append(pre, it)
		} else {
			rest = append(rest, it)
		}
	}
	verb := "uploading"
	if dryRun {
		verb = "would upload"
	}
	fmt.Printf("panel runs firmware %d, this build is %d: %s %d files\n",
		have[0], lf.Version, verb, len(items))
	if dryRun {
		return nil
	}
	var notice, progress *uint16
	if lf.NoticePage != nil {
		page := uint16(*lf.NoticePage)
		notice = &page
		if lf.NoticeProgressVP != 0 {
			vp := uint16(lf.NoticeProgressVP)
			progress = &vp
		}
	}
	if err := d.WaitIdle(); err != nil {
		return err
	}
	// Writing 14.bin while the GUI draws from flash wedges VP 0x00AA.
	if err := d.StopRefresh(); err != nil {
		return fmt.Errorf("freeze GUI: %w", err)
	}
	var display *dwin.SlotData
	var after []dwin.SlotData
	for i := range rest {
		if rest[i].Slot == 14 {
			display = &rest[i]
		} else {
			after = append(after, rest[i])
		}
	}
	if display == nil {
		return fmt.Errorf("firmware has no 14_display.bin")
	}
	if err := d.UploadSlot(display.Slot, display.Data, dwin.DefaultDelayMS); err != nil {
		return fmt.Errorf("upload display table: %w", err)
	}
	if err := d.Reset(); err != nil {
		return fmt.Errorf("restart after display table: %w", err)
	}
	if !d.WaitReady(15 * time.Second) {
		return fmt.Errorf("panel did not answer version reads after the display table")
	}
	// keep_slots (the notice title font) follow the reboot, before that page is shown.
	for _, it := range pre {
		if err := d.UploadSlot(it.Slot, it.Data, dwin.DefaultDelayMS); err != nil {
			return fmt.Errorf("upload slot %d: %w", it.Slot, err)
		}
	}
	if notice != nil {
		_ = d.SetPage(*notice)
		time.Sleep(350 * time.Millisecond)
		if progress != nil {
			_ = d.WriteVP(*progress, []uint16{0})
		}
	}
	if _, err := d.UploadFiles(after, dwin.DefaultDelayMS, nil, progress, nil); err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	if err := d.EndUpdate(); err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	// The panel reboots after the update: wait for it to answer before writing anything,
	// otherwise the page keeps the empty init values from 22_init.
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := d.ReadVP(uint16(lf.VersionVP), 1); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("panel did not answer after the update")
		}
		time.Sleep(500 * time.Millisecond)
	}
	fmt.Println("firmware updated")
	return nil
}

// cp1251 maps a UTF-8 string to the single-byte code page the panel's font library uses.
// ASCII passes through; Cyrillic letters sit at 0xC0..0xFF, with Ё/ё at 0xA8/0xB8.
func cp1251(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80:
			out = append(out, byte(r))
		case r >= 0x410 && r <= 0x44F: // А-я
			out = append(out, byte(r-0x410+0xC0))
		case r == 0x401: // Ё
			out = append(out, 0xA8)
		case r == 0x451: // ё
			out = append(out, 0xB8)
		default:
			out = append(out, '?')
		}
	}
	return out
}

// readManifest loads lang.json/ui.json from an explicit path, then the build output
// folder, then the copy embedded at build time.
func readManifest(name, path string) ([]byte, string, error) {
	if path != "" {
		data, err := os.ReadFile(path)
		return data, path, err
	}
	for _, candidate := range []string{filepath.Join("out", name), name} {
		if data, err := os.ReadFile(candidate); err == nil {
			return data, candidate, nil
		}
	}
	data, err := embedded.ReadFile("embed/" + name)
	return data, "embedded:" + name, err
}

func putText(d *dwin.Display, vp uint16, text string, w int) error {
	buf := make([]byte, w*2)
	copy(buf, cp1251(text))
	wordsOut := make([]uint16, w)
	for i := 0; i < w; i++ {
		wordsOut[i] = binary.BigEndian.Uint16(buf[i*2 : i*2+2])
	}
	return d.WriteVP(vp, wordsOut)
}

func setLanguage(d *dwin.Display, lf langFile, name string) error {
	for key, text := range lf.Langs[name] {
		if err := putText(d, lf.VPs[key], text, words); err != nil {
			return err
		}
	}
	return nil
}

// netRows renders one line per network interface: name, IPv4 address and prefix.
// Only the first three fit on the page; the last line counts the rest.
func netRows(limit int) []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{"no network"}
	}
	var out []string
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		if strings.HasPrefix(iface.Name, "docker") || strings.HasPrefix(iface.Name, "br-") ||
			strings.HasPrefix(iface.Name, "veth") || strings.HasPrefix(iface.Name, "virbr") {
			continue // container bridges are noise on a 480 px page
		}
		line := iface.Name
		var ips []string
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok {
				if ip4 := ipnet.IP.To4(); ip4 != nil {
					ips = append(ips, fmt.Sprintf("%s/%d", ip4, ones(ipnet.Mask)))
				}
			}
		}
		switch {
		case len(ips) > 0:
			line += "  " + strings.Join(ips, " ")
		case iface.Flags&net.FlagUp != 0:
			line += "  (no ipv4)"
		default:
			line += "  down"
		}
		if len(line) > 31 {
			line = line[:31]
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return []string{"no network"}
	}
	if len(out) > limit {
		rest := len(out) - limit + 1
		out = append(out[:limit-1], fmt.Sprintf("+%d more", rest))
	}
	return out
}

// ones counts the set bits of an IPv4 mask.
func ones(mask net.IPMask) int {
	n := 0
	for _, b := range mask {
		for b != 0 {
			n += int(b & 1)
			b >>= 1
		}
	}
	return n
}

// hostUptime is the machine's uptime; a platform without /proc/uptime reports the
// running process age instead of a placeholder.
func hostUptime() string {
	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		if fields := strings.Fields(string(raw)); len(fields) > 0 {
			if secs, err := strconv.ParseFloat(fields[0], 64); err == nil {
				h := int(secs) / 3600
				m := (int(secs) % 3600) / 60
				return fmt.Sprintf("up %dh %02dm", h, m)
			}
		}
	}
	return "up " + time.Since(started).Truncate(time.Minute).String()
}

func hostName() string {
	name, err := os.Hostname()
	if err != nil {
		return runtime.GOOS
	}
	return name
}

// logger prints timestamped lines so a long run can be followed from the terminal.
type logger struct{ off bool }

func newLogger(off bool) *logger { return &logger{off: off} }

func (l *logger) printf(format string, args ...any) {
	if l.off {
		return
	}
	fmt.Printf("%s  "+format+"\n", append([]any{time.Now().Format("15:04:05")}, args...)...)
}

func main() {
	defPort := "auto"
	port := flag.String("port", defPort, "serial port, or auto to probe the host's ports")
	baud := flag.Int("baud", 115200, "baud rate")
	langName := flag.String("lang", "", "language to start with (default: lang.json default)")
	langPath := flag.String("lang-file", "",
		"language table (default: ./out/lang.json, then the copy embedded at build time)")
	uiPath := flag.String("ui-file", "",
		"page -> background library manifest (default: ./out/ui.json, or next to lang.json)")
	period := flag.Duration("period", 120*time.Millisecond, "curve sample period")
	noUpdate := flag.Bool("no-update", false, "never flash the panel, even when versions differ")
	quiet := flag.Bool("quiet", false, "do not print the per-second status line")
	dryRun := flag.Bool("check-update", false, "only report whether the panel needs a flash")
	force := flag.Bool("force-update", false, "flash even when the versions match")
	firmwareDir := flag.String("firmware-dir", "",
		"DWIN_SET folder to flash instead of the embedded one")
	flag.Parse()

	raw, source, err := readManifest("lang.json", *langPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot read the language table: %v\n"+
			"pass --lang-file <path> to use another project's lang.json\n", err)
		os.Exit(1)
	}
	var lf langFile
	if err := json.Unmarshal(raw, &lf); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", source, err)
		os.Exit(1)
	}
	// ui.json is optional: without it pages are switched directly, without selecting the
	// background library that carries them.
	var screens *dwin.Screens
	if uraw, usource, uerr := readManifest("ui.json", *uiPath); uerr == nil {
		if screens, err = dwin.ParseScreens(uraw); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", usource, err)
			os.Exit(1)
		}
	} else {
		fmt.Fprintf(os.Stderr, "ui.json not found (%v): page changes will not switch ICLs\n", uerr)
	}
	current := *langName
	if current == "" {
		current = lf.Default
	}
	if _, ok := lf.Langs[current]; !ok {
		fmt.Fprintf(os.Stderr, "language %q is not in lang.json\n", current)
		os.Exit(1)
	}

	portName := *port
	if portName == "" || portName == "auto" {
		found, err := serial.FindOrFail(*baud)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		portName = found
	}
	dev, err := serial.Open(portName, *baud)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", portName, err)
		os.Exit(1)
	}
	d := dwin.New(dev)
	if err := flashIfOutdated(d, lf, *firmwareDir, *dryRun || *noUpdate, *force); err != nil {
		fmt.Fprintln(os.Stderr, "update:", err)
		// A half-written panel needs another attempt, so exit and let the service restart
		// us: with a panel-attached unit that is a retry every RestartSec (10 s).
		os.Exit(1)
	}
	if *dryRun {
		return
	}
	defer d.Close()

	showPage := func(page uint16) error {
		if screens != nil {
			return screens.ShowPage(d, page)
		}
		return d.SetPage(page)
	}
	if err := showPage(0); err != nil {
		fmt.Fprintf(os.Stderr, "page: %v\n", err)
		os.Exit(1)
	}
	lastPage := uint16(0)
	if err := setLanguage(d, lf, current); err != nil {
		fmt.Fprintf(os.Stderr, "language: %v\n", err)
	}
	ver, _ := d.Version()
	w, h, _ := d.Resolution()
	if w > h { // the UI canvas is landscape, the panel reports its native orientation
		w, h = h, w
	}
	rows := []struct {
		vp   uint16
		text string
	}{
		{vpGUI, fmt.Sprintf("GUI %d / OS %d", ver.GUI, ver.OS)},
		{vpScreen, fmt.Sprintf("%dx%d px", h, w)}, // canvas: landscape
		{vpHost, hostName()},
		{vpUptime, hostUptime()},
	}
	for _, r := range rows {
		_ = putText(d, r.vp, r.text, rowWords)
	}
	// the interface list is written once: the page is a static report, not a live view
	for i, iface := range netRows(len(vpNetRows)) {
		_ = putText(d, vpNetRows[i], iface, rowWords)
	}
	d.StartClock(time.Second)
	defer d.StopClock()
	fmt.Printf("connected on %s, language %s\n", portName, current)

	// one status line a second keeps a headless run observable; --quiet turns it off
	logger := newLogger(*quiet)
	value, phase := 0, 0.0
	frame := 0
	lastLog := time.Now()
	for {
		frame++
		events, _ := d.PollEvents(0)
		if page, err := d.Page(); err == nil && page != lastPage {
			// A touch key switched the page; if it lives in the other background library,
			// select that library before repainting.
			if err := showPage(page); err == nil {
				lastPage = page
				logger.printf("page %d", page)
			}
		}
		for _, ev := range events {
			if ev.VP == vpKey && len(ev.Words) > 0 {
				switch ev.Words[0] & 0xFF {
				case 1:
					current = "en"
				case 2:
					current = "ru"
				}
				_ = setLanguage(d, lf, current)
				_ = d.WriteVP(vpKey, []uint16{0})
				logger.printf("key 0x%02X: language -> %s", ev.Words[0]&0xFF, current)
			}
		}
		value = (value + 7) % 1000
		pct := uint16(value * 100 / 1000)
		_ = d.WriteVP(vpValue, []uint16{uint16(value)})
		_ = d.WriteVP(vpBar, []uint16{pct})
		_ = d.WriteVP(vpPct, []uint16{pct})
		phase += period.Seconds()
		a := uint16(500 + 400*math.Sin(phase))
		b := uint16(500 + 400*math.Sin(phase*1.7+1))
		_ = d.WriteCurve(0x01, []uint16{a})
		_ = d.WriteCurve(0x02, []uint16{b})
		if time.Since(lastLog) >= time.Second {
			page, _ := d.Page()
			logger.printf("page %d | value %d (%d%%) | curves 0x%04X 0x%04X | lang %s | frame %d",
				page, value, pct, a, b, current, frame)
			lastLog = time.Now()
		}
		time.Sleep(*period)
	}
}
