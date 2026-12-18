package main

import (
	"os/exec"
	"testing"
	"time"
)

func TestSaneWindowsMode(t *testing.T) {
	// What term.ReadPassword leaves behind when Ctrl+C ends the program mid-prompt:
	// processed input on, echo and line input off. And a raw mode as Node.js sets it.
	for _, broken := range []uint32{winProcessedInput, winVTInput, 0} {
		got := saneWindowsMode(broken | 0x0080) // 0x0080: another flag, kept
		if got&(winProcessedInput|winLineInput|winEchoInput) != winProcessedInput|winLineInput|winEchoInput {
			t.Errorf("saneWindowsMode(%#x) = %#x: echo, line or processed input still off", broken, got)
		}
		if got&winVTInput != 0 {
			t.Errorf("saneWindowsMode(%#x) = %#x: virtual terminal input still on", broken, got)
		}
		if got&0x0080 == 0 {
			t.Errorf("saneWindowsMode(%#x) = %#x: dropped an unrelated flag", broken, got)
		}
	}
}

// Ctrl+C while `claude setup-token` runs stops that program, not pocketagent-setup.
func TestInterruptDuringChildKeepsRunning(t *testing.T) {
	if isWindows() {
		t.Skip("signals to the parent are sent with kill(1) here")
	}
	setupConsole()
	start := time.Now()
	err := runInteractive(exec.Command("sh", "-c", "kill -INT $PPID; sleep 0.2; exit 130"))
	if err == nil {
		t.Fatal("the child's exit status 130 should come back as an error")
	}
	if time.Since(start) < 150*time.Millisecond {
		t.Fatal("the child did not run to its end")
	}
	if childAlive.Load() {
		t.Fatal("still marked as running a child")
	}
	// Reaching this line means the interrupt did not end the test process.
}
