package diskfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildGPTFAT32RoundTrip(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	for _, item := range []struct {
		rel  string
		body string
	}{
		{"EFI/BOOT/BOOTx64.efi", "boot-binary"},
		{"EFI/OC/config.plist", "<plist><dict/></plist>"},
		{"com.apple.recovery.boot/BaseSystem.chunklist", strings.Repeat("chunk", 1024)},
	} {
		p := filepath.Join(src, filepath.FromSlash(item.rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(item.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	img := filepath.Join(tmp, "esp.img")
	if err := BuildGPTFAT32(src, img, "RECOVERY", 36<<20); err != nil {
		t.Fatalf("BuildGPTFAT32: %v", err)
	}

	f, err := os.Open(img)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	esp, err := FindGPTPartitionByType(NewFileReader(f), ESPTypeGUID)
	if err != nil {
		t.Fatalf("FindGPTPartitionByType: %v", err)
	}
	fs, err := OpenFAT32(NewFileReader(f), esp.ByteOffset())
	if err != nil {
		t.Fatalf("OpenFAT32: %v", err)
	}

	checkFile := func(parts []string, want string) {
		t.Helper()
		dirCluster := fs.RootCluster
		for i, name := range parts {
			ent, err := fs.FindInDir(dirCluster, name)
			if err != nil || ent == nil {
				t.Fatalf("FindInDir(%q): %v / %v", name, ent, err)
			}
			if i+1 < len(parts) {
				dirCluster = ent.FirstCluster
				continue
			}
			got, err := fs.ReadChain(ent.FirstCluster, int64(ent.Size))
			if err != nil {
				t.Fatalf("ReadChain(%q): %v", name, err)
			}
			if string(got) != want {
				t.Fatalf("%s content mismatch: got %d bytes, want %d bytes", name, len(got), len(want))
			}
		}
	}

	checkFile([]string{"EFI", "BOOT", "BOOTx64.efi"}, "boot-binary")
	checkFile([]string{"EFI", "OC", "config.plist"}, "<plist><dict/></plist>")
	checkFile([]string{"com.apple.recovery.boot", "BaseSystem.chunklist"}, strings.Repeat("chunk", 1024))
}
