package goldengate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nwflower/reims-go/internal/macos/opencore"
)

const minimalSamplePlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>#WARNING - 1</key><string>sample</string>
	<key>ACPI</key><dict><key>Add</key><array/></dict>
	<key>Booter</key><dict><key>Quirks</key><dict/></dict>
	<key>DeviceProperties</key><dict><key>Add</key><dict/><key>Delete</key><dict/></dict>
	<key>Kernel</key><dict><key>Emulate</key><dict/><key>Quirks</key><dict/><key>Add</key><array/><key>Patch</key><array/></dict>
	<key>Misc</key><dict><key>Boot</key><dict/><key>Debug</key><dict/><key>Security</key><dict/><key>Serial</key><dict/></dict>
	<key>NVRAM</key><dict><key>Add</key><dict/><key>Delete</key><dict/></dict>
	<key>PlatformInfo</key><dict><key>Generic</key><dict/></dict>
	<key>UEFI</key><dict><key>APFS</key><dict/><key>Drivers</key><array/><key>Output</key><dict/><key>Quirks</key><dict/></dict>
</dict>
</plist>`

func makePPM(w, h int, fill func(x, y int) (r, g, b byte)) []byte {
	hdr := []byte(fmt.Sprintf("P6\n%d %d\n255\n", w, h))
	px := make([]byte, w*h*3)
	for y := range h {
		for x := range w {
			r, g, b := fill(x, y)
			off := (y*w + x) * 3
			px[off], px[off+1], px[off+2] = r, g, b
		}
	}
	return append(hdr, px...)
}

func TestPPMHasRecoveryMenubar(t *testing.T) {
	black := makePPM(800, 600, func(_, _ int) (byte, byte, byte) { return 0, 0, 0 })
	if _, _, ready := ppmHasRecoveryMenubar(black); ready {
		t.Fatal("black screen falsely detected as Recovery GUI")
	}

	light := makePPM(1280, 800, func(_, y int) (byte, byte, byte) {
		if y < 24 {
			return 230, 230, 230
		}
		return 60, 60, 60
	})
	if w, h, ready := ppmHasRecoveryMenubar(light); !ready || w != 1280 || h != 800 {
		t.Fatalf("light Recovery screen not detected: w=%d h=%d ready=%v", w, h, ready)
	}

	darkTahoe := makePPM(1280, 800, func(x, y int) (byte, byte, byte) {
		if y >= 8 && y < 22 {
			if x >= 20 && x < 100 && y >= 10 && y < 18 {
				return 220, 220, 220
			}
			return 40, 40, 40
		}
		return 20, 20, 20
	})
	if _, _, ready := ppmHasRecoveryMenubar(darkTahoe); !ready {
		t.Fatal("dark Tahoe Recovery screen not detected")
	}
}

func TestBuildRecoveryAndFinalGoldenGatePlist(t *testing.T) {
	rec, err := buildRecoveryConfigPlist([]byte(minimalSamplePlist))
	if err != nil {
		t.Fatalf("buildRecoveryConfigPlist: %v", err)
	}
	if lang, ok := opencore.ReadPrevLang(rec); !ok || lang != "en:252" {
		t.Fatalf("ReadPrevLang(recovery) = (%q, %v), want en:252", lang, ok)
	}
	if strings.Contains(string(rec), "#WARNING") {
		t.Fatal("expected #WARNING keys to be removed")
	}

	tmp := t.TempDir()
	kextsDir := filepath.Join(tmp, "Kexts")
	drvDir := filepath.Join(tmp, "Drivers")
	for _, k := range []string{"Lilu.kext", "VirtualSMC.kext", "RgfxPointerFix.kext"} {
		if err := os.MkdirAll(filepath.Join(kextsDir, k), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.MkdirAll(drvDir, 0o755)
	_ = os.WriteFile(filepath.Join(drvDir, "apfs.efi"), []byte("apfs"), 0o644)

	fin, err := buildFinalGoldenGatePlist([]byte(minimalSamplePlist), kextsDir, drvDir, nil, "3c:22:fb:11:22:33", "1920x1080")
	if err != nil {
		t.Fatalf("buildFinalGoldenGatePlist: %v", err)
	}
	finStr := string(fin)
	for _, want := range []string{"Lilu.kext", "VirtualSMC.kext", "RgfxPointerFix.kext", "apfs.efi", "1920x1080", "iMac20,1", "-lilubetaall"} {
		if !strings.Contains(finStr, want) {
			t.Fatalf("final plist missing %q", want)
		}
	}
}

func TestCheckIPSWBuildDiskSpace(t *testing.T) {
	if err := checkIPSWBuildDiskSpace(12.5); err == nil {
		t.Fatal("expected error when free space is below minimum")
	}
	if err := checkIPSWBuildDiskSpace(60); err != nil {
		t.Fatalf("unexpected error for 60 GB free: %v", err)
	}
	if err := checkIPSWBuildDiskSpace(0); err != nil {
		t.Fatalf("unknown free space (0) should not fail: %v", err)
	}
}
