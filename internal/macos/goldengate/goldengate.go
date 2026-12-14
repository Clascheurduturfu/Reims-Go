package goldengate

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Nwflower/reims-go/internal/config"
	"github.com/Nwflower/reims-go/internal/driver"
	"github.com/Nwflower/reims-go/internal/filelock"
	"github.com/Nwflower/reims-go/internal/plugin"
	rt "github.com/Nwflower/reims-go/internal/runtime"
)

const (
	DriverID       = driver.BuiltinGoldenGateDriverID
	RuntimeKind    = rt.GoldenGateKind
	goldenGateAPI  = "0.1.0"
	profileFile    = "goldengate.json"
	processFile    = "goldengate-process.json"
	staticCPUModel = "Haswell-noTSX,stepping=3,vendor=GenuineIntel,+ssse3,+sse4.2,+popcnt,+avx,+avx2,+aes,+xsave,+xsaveopt,-arat,-pcid,-tsc-deadline,enforce"
)

type GoldenGateDriver struct {
	config func() config.Config
	images driver.ConsoleFrameImages
}

var (
	_ driver.Driver         = (*GoldenGateDriver)(nil)
	_ driver.LogDriver      = (*GoldenGateDriver)(nil)
	_ driver.DriverMetadata = (*GoldenGateDriver)(nil)
	_ driver.ActionDriver   = (*GoldenGateDriver)(nil)
)

func NewDriver(cfg func() config.Config, images ...driver.ConsoleFrameImages) *GoldenGateDriver {
	var img driver.ConsoleFrameImages
	if len(images) > 0 {
		img = images[0]
	}
	return &GoldenGateDriver{config: cfg, images: img}
}

func (d *GoldenGateDriver) InvokeAction(ctx context.Context, _ string, action string, params map[string]any) (any, error) {
	if action != "import_local_engine" {
		return nil, fmt.Errorf("unsupported Golden Gate action %q", action)
	}
	cfg := d.config()
	srcDir, _ := params["dir"].(string)
	if strings.TrimSpace(srcDir) == "" {
		locals := DetectLocalEngines()
		if len(locals) == 0 {
			return nil, errors.New("no local Golden Gate engine found under Reims\\Engines")
		}
		srcDir = locals[0].Dir
	}
	return ImportLocalEngine(ctx, &cfg, srcDir)
}

func (*GoldenGateDriver) ID() string { return DriverID }

func (*GoldenGateDriver) DisplayName() plugin.LocalizedText {
	return plugin.LocalizedText{
		ZhCN: "macOS 27 Golden Gate（x86-64 / HAO）",
		EnUS: "macOS 27 Golden Gate (x86-64 / HAO)",
	}
}

func (*GoldenGateDriver) RuntimeKind() string     { return RuntimeKind }
func (*GoldenGateDriver) RuntimeAPIRange() string { return goldenGateAPI }
func (*GoldenGateDriver) ConsoleEndpoint() string { return "qmp" }
func (*GoldenGateDriver) PasteCombo() string      { return "meta_l+v" }
func (*GoldenGateDriver) Keymap() string          { return "" }

func (*GoldenGateDriver) Capabilities() []string {
	// Keep adopted Golden Gate VMs safe: omit snapshot/resize/disk_optimize/opencore.
	return []string{driver.CapQMP, driver.CapSSH, driver.CapAffinity, "serial_log"}
}

func (d *GoldenGateDriver) SettingsSchema() *plugin.SettingsSchema {
	minCPUs, maxCPUs := float64(1), float64(64)
	return &plugin.SettingsSchema{
		Scope: "vm",
		Order: []string{"memory", "cpus", "resolution", "gpu", "amd_unified_layer", "tools_iso"},
		Properties: map[string]plugin.SettingProperty{
			"memory": {
				Type:  "string",
				Title: plugin.LocalizedText{ZhCN: "虚拟机内存", EnUS: "VM memory"},
				Description: plugin.LocalizedText{
					ZhCN: "分配给 macOS 27 的内存大小，例如 8G 或 16G（推荐 16G）",
					EnUS: "Memory allocated to macOS 27, e.g. 8G or 16G (16G recommended)",
				},
				Default: "16G",
			},
			"cpus": {
				Type: "integer", Title: plugin.LocalizedText{ZhCN: "CPU 核心数", EnUS: "CPU cores"},
				Default: 8, Minimum: &minCPUs, Maximum: &maxCPUs,
			},
			"resolution": {
				Type: "string", Title: plugin.LocalizedText{ZhCN: "显示分辨率", EnUS: "Display resolution"},
				Default: "1920x1080",
			},
			"gpu": {
				Type: "string", Title: plugin.LocalizedText{ZhCN: "显卡选择器（auto / VID:DID / ICD）", EnUS: "GPU selector (auto / VID:DID / ICD)"},
				Default: "auto",
			},
			"amd_unified_layer": {
				Type:  "boolean",
				Title: plugin.LocalizedText{ZhCN: "AMD 统一内存层（修复 Liquid Glass 阴影）", EnUS: "AMD Unified Memory Vulkan Layer (Liquid Glass fix)"},
				Description: plugin.LocalizedText{
					ZhCN: "仅在独立 AMD 显卡子进程内注入，避免 macOS 27 UI 交替暗影",
					EnUS: "Scoped only to the child QEMU process on discrete AMD GPUs to fix macOS 27 Liquid Glass alternating dark shadows",
				},
				Default: true,
			},
			"tools_iso": {
				Type: "string", Title: plugin.LocalizedText{ZhCN: "工具镜像（ReimsTools.iso）", EnUS: "Tools ISO (ReimsTools.iso)"},
			},
		},
	}
}

func (d *GoldenGateDriver) CreateSchema() *plugin.SettingsSchema {
	return &plugin.SettingsSchema{
		Scope: "vm",
		Order: []string{"adopt_dir", "import_mode"},
		Properties: map[string]plugin.SettingProperty{
			"adopt_dir": {
				Type:  "string",
				Title: plugin.LocalizedText{ZhCN: "已有 ReimsManager Golden Gate 虚拟机目录", EnUS: "Existing ReimsManager Golden Gate VM folder"},
				Description: plugin.LocalizedText{
					ZhCN: "指向包含 state/config.json 的现有 Golden Gate 目录",
					EnUS: "Point to an existing Golden Gate folder containing state/config.json",
				},
			},
			"import_mode": {
				Type:  "string",
				Title: plugin.LocalizedText{ZhCN: "导入方式", EnUS: "Import mode"},
				Description: plugin.LocalizedText{
					ZhCN: "“复制合并”可将多层 CoW 压平到 Reims-Go（固态盘推荐）；若数据目录在机械盘，建议选 CoW 叠加或直接引用。",
					EnUS: "Copy flattens the disk into Reims-Go (faster I/O on SSD). Use Overlay or Link if Reims-Go is on a slower drive.",
				},
				Enum: []string{"copy", "overlay", "link"},
				EnumLabels: []plugin.LocalizedText{
					{ZhCN: "复制合并", EnUS: "Copy (flatten)"},
					{ZhCN: "CoW 叠加", EnUS: "CoW overlay"},
					{ZhCN: "直接引用", EnUS: "Link in place"},
				},
				Default: "copy",
			},
		},
	}
}

func ggRoot(cfg config.Config) string {
	return filepath.Join(cfg.XDGDataDir(), "goldengate", "vms")
}

func samePathFold(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func (d *GoldenGateDriver) directory(name string) (string, error) {
	if !reVMName.MatchString(name) {
		return "", fmt.Errorf("invalid Golden Gate VM name %q", name)
	}
	return filepath.Abs(filepath.Join(ggRoot(d.config()), name))
}

func lockGGDir(dir string) (func(), error) {
	lock, err := os.OpenFile(filepath.Join(dir, ".goldengate.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	ok, err := filelock.TryLock(lock)
	if err != nil || !ok {
		_ = lock.Close()
		if err == nil {
			err = errors.New("another Golden Gate operation is in progress")
		}
		return nil, err
	}
	return func() {
		filelock.Unlock(lock)
		_ = lock.Close()
	}, nil
}

func (d *GoldenGateDriver) withVM(name string, fn func(string, ggProcess) error) error {
	dir, err := d.directory(name)
	if err != nil {
		return err
	}
	release, err := lockGGDir(dir)
	if err != nil {
		return err
	}
	defer release()
	if _, err := os.Stat(filepath.Join(dir, profileFile)); err != nil {
		return err
	}
	proc, err := ggLiveProcess(dir)
	if err != nil {
		return err
	}
	return fn(dir, proc)
}

func (d *GoldenGateDriver) List(ctx context.Context) ([]driver.VMInfo, error) {
	items, err := os.ReadDir(ggRoot(d.config()))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []driver.VMInfo
	for _, item := range items {
		if !item.IsDir() {
			continue
		}
		if info, showErr := d.Show(ctx, item.Name()); showErr == nil {
			out = append(out, info)
		}
	}
	return out, nil
}

// Inventory keeps registered Golden Gate VMs visible even if the plugin is disabled.
func Inventory(dataRoot string) ([]driver.VMInfo, error) {
	if strings.TrimSpace(dataRoot) == "" {
		return nil, nil
	}
	cfg := config.Config{DataRoot: dataRoot}
	d := NewDriver(func() config.Config { return cfg })
	return d.List(context.Background())
}

func diskMetrics(path string) (actual, virtual int64) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0
	}
	actual = info.Size()
	f, err := os.Open(path)
	if err != nil {
		return actual, 0
	}
	defer f.Close()
	var hdr [32]byte
	if n, err := io.ReadFull(f, hdr[:]); err == nil && n == len(hdr) && string(hdr[:4]) == "QFI\xfb" {
		virtual = int64(binary.BigEndian.Uint64(hdr[24:32]))
	}
	return actual, virtual
}

func (d *GoldenGateDriver) Show(_ context.Context, name string) (driver.VMInfo, error) {
	dir, err := d.directory(name)
	if err != nil {
		return driver.VMInfo{}, err
	}
	p, err := readGGProfile(dir)
	if err != nil {
		return driver.VMInfo{}, err
	}
	proc, err := ggLiveProcess(dir)
	state := "stopped"
	var pid *int
	if err != nil {
		state = "broken"
	} else if proc.PID != 0 {
		state = "running"
		pid = &proc.PID
	}
	var endpoints []driver.VMEndpoint
	if p.LastSSHPort > 0 {
		endpoints = append(endpoints, driver.VMEndpoint{
			Kind:  driver.EndpointSSH,
			Host:  "127.0.0.1",
			Port:  p.LastSSHPort,
			Ready: state == "running",
		})
	}
	diskActual, diskVirtual := diskMetrics(p.ActiveDisk)
	return driver.VMInfo{
		Name:         name,
		DriverID:     d.ID(),
		DriverName:   d.DisplayName().EnUS,
		State:        state,
		PID:          pid,
		CPUs:         p.CPUs,
		Memory:       fmt.Sprintf("%dM", p.MemoryMiB),
		DiskSummary:  p.ActiveDisk,
		DiskPath:     p.ActiveDisk,
		Directory:    dir,
		Network:      true,
		SSHPort:      p.LastSSHPort,
		Capabilities: d.Capabilities(),
		Endpoints:    endpoints,
		GuestOS:      &driver.GuestOSInfo{Family: driver.GuestFamilyMacOS, Version: "27.2.1", Arch: "x86_64"},
		Phase:        driver.PhaseNormal,
		DriverData: map[string]any{
			"memory":             fmt.Sprintf("%dM", p.MemoryMiB),
			"cpus":               p.CPUs,
			"resolution":         p.Resolution,
			"graphics":           "reims-vgpu",
			"gpu":                p.GPU,
			"amd_unified_layer":  p.AMDUnifiedLayer,
			"tools_iso":          p.ToolsISO,
			"disk_controller":    "sata",
			"disk_actual_bytes":  diskActual,
			"disk_virtual_bytes": diskVirtual,
			"adopted":            p.Adopted,
			"import_mode":        p.ImportMode,
			"overlay_mode":       p.OverlayMode,
			"source_dir":         p.SourceDir,
			"serial_log":         filepath.Join(dir, "serial.log"),
		},
	}, nil
}

func (d *GoldenGateDriver) ReadLogs(_ context.Context, name string, serial bool) (string, error) {
	dir, err := d.directory(name)
	if err != nil {
		return "", err
	}
	logName := "qemu.log"
	if serial {
		logName = "serial.log"
	}
	f, err := os.Open(filepath.Join(dir, logName))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	const maxBytes = 1024 * 1024
	if info.Size() > maxBytes {
		if _, err := f.Seek(info.Size()-maxBytes, io.SeekStart); err != nil {
			return "", err
		}
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes))
	return string(raw), err
}
