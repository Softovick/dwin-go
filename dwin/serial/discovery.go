package serial

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// versionRead asks for one word at VP 0x000F (the GUI/OS version register).
var versionRead = []byte{0x5A, 0xA5, 0x04, 0x83, 0x00, 0x0F, 0x01}

// Candidates lists the ports worth probing, most likely first.
func Candidates() []string {
	if runtime.GOOS == "windows" {
		out := make([]string, 0, 20)
		for n := 1; n <= 20; n++ {
			out = append(out, "COM"+itoa(n))
		}
		return out
	}
	patterns := []string{"/dev/serial/by-id/*", "/dev/ttyUSB*", "/dev/ttyACM*",
		"/dev/ttyS*", "/dev/ttyAMA*"} // the last two: the panel on an on-board UART
	if runtime.GOOS == "darwin" {
		patterns = []string{"/dev/cu.usb*", "/dev/tty.usb*"}
	}
	skip := ConsolePorts(cmdline())
	var out []string
	for _, pattern := range patterns {
		matches, _ := filepath.Glob(pattern)
		sort.Strings(matches)
		for _, name := range matches {
			if !skip[name] {
				out = append(out, name)
			}
		}
	}
	return out
}

// ConsolePorts are the devices a kernel `console=` argument prints to: probing them would
// mix binary frames into the kernel log, so they are left alone.
func ConsolePorts(cmdline string) map[string]bool {
	skip := map[string]bool{}
	for _, token := range strings.Fields(cmdline) {
		name, ok := strings.CutPrefix(token, "console=")
		if !ok {
			continue
		}
		name, _, _ = strings.Cut(name, ",")
		if strings.HasPrefix(name, "tty") {
			skip["/dev/"+name] = true
		}
	}
	return skip
}

func cmdline() string {
	data, err := os.ReadFile("/proc/cmdline")
	if err != nil {
		return ""
	}
	return string(data)
}

// Probe reports whether the port answers the version read.
func Probe(port string, baudrate int, timeout time.Duration) bool {
	if baudrate == 0 {
		baudrate = 115200
	}
	t, err := Open(port, baudrate)
	if err != nil {
		return false
	}
	defer t.Close()
	if err := t.SetReadTimeout(timeout); err != nil {
		return false
	}
	if _, err := t.Write(versionRead); err != nil {
		return false
	}
	buf := make([]byte, 8)
	n, err := t.Read(buf)
	if err != nil && n == 0 {
		return false
	}
	// a getty on the port echoes our own frame back (length 0x04); the panel answers a
	// read with 5A A5 06 83 <vp> <words> <data>, so match the whole header
	return n >= 6 && buf[0] == 0x5A && buf[1] == 0xA5 && buf[2] == 0x06 &&
		buf[3] == 0x83 && buf[4] == versionRead[4] && buf[5] == versionRead[5]
}

// FromEnv returns $DWIN_PORT, so a machine can pin the port without flags.
func FromEnv() string {
	return strings.TrimSpace(os.Getenv("DWIN_PORT"))
}

// Find returns the first port that looks like a DWIN panel, or "" when none answers.
// $DWIN_PORT short-circuits the probe when it is set.
func Find(baudrate int, timeout time.Duration) string {
	if port := FromEnv(); port != "" {
		return port
	}
	for _, port := range Candidates() {
		if Probe(port, baudrate, timeout) {
			return port
		}
	}
	return ""
}

// FindOrFail is Find with the usual demo message: callers print it and exit.
func FindOrFail(baudrate int) (string, error) {
	if port := Find(baudrate, 250*time.Millisecond); port != "" {
		return port, nil
	}
	return "", &NoDisplayError{Tried: Candidates()}
}

// NoDisplayError reports that no serial port answered.
type NoDisplayError struct {
	Tried []string
}

func (e *NoDisplayError) Error() string {
	return "no DWIN display answered; tried: " + strings.Join(e.Tried, ", ") +
		" (pass --port <name> if the panel is on another port)"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [3]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
