package serial

import "testing"

// The kernel console shares the UART header with the panel on some boards; probing it
// would mix binary frames into the boot log.
func TestConsolePorts(t *testing.T) {
	got := ConsolePorts("root=/dev/mmcblk0p1 console=ttyS2,1500000 console=tty1 quiet")
	if len(got) != 2 || !got["/dev/ttyS2"] || !got["/dev/tty1"] {
		t.Fatalf("console ports = %v", got)
	}
	if len(ConsolePorts("root=/dev/mmcblk0p1 quiet")) != 0 {
		t.Fatalf("a kernel without a serial console must leave every port probed")
	}
	skip := ConsolePorts(cmdline())
	for _, name := range Candidates() {
		if skip[name] {
			t.Fatalf("candidate %s is the kernel console", name)
		}
	}
}
