package window

import "strings"

type FramelessMode int

const (
	FramelessModePopupCompat FramelessMode = iota
	FramelessModeNativeFrame
)

func (m FramelessMode) String() string {
	if m == FramelessModeNativeFrame {
		return "native"
	}
	return "popup"
}

type DisplayEnvironment struct {
	OSMajor           uint32
	OSMinor           uint32
	OSBuild           uint32
	IsRemoteSession   bool
	AdapterDeviceName string
	AdapterDeviceStr  string
	AdapterDeviceID   string
	GLVendor          string
	GLRenderer        string
	ModeOverride      string
}

var nonDiscreteNvidiaAdapterTokens = []string{
	"ven_8086",
	"intel",
	"ven_1002",
	"ven_1022",
	"amd",
	"radeon",
	"microsoft",
	"basic",
	"render driver",
	"parsec",
	"idd",
	"mumu",
}

var nonHardwareNvidiaGLTokens = []string{
	"intel",
	"amd",
	"radeon",
	"mesa",
	"llvmpipe",
	"softpipe",
	"swrast",
	"gdi generic",
	"microsoft",
	"d3d12",
	"basic",
}

func SelectFramelessMode(env DisplayEnvironment) FramelessMode {
	switch strings.ToLower(strings.TrimSpace(env.ModeOverride)) {
	case "popup":
		return FramelessModePopupCompat
	case "native":
		return FramelessModeNativeFrame
	}

	if env.OSMajor > 10 || (env.OSMajor == 10 && env.OSBuild >= 22000) {
		return FramelessModeNativeFrame
	}

	if env.IsRemoteSession {
		return FramelessModePopupCompat
	}

	if isDiscreteNvidiaAdapter(env.AdapterDeviceName, env.AdapterDeviceStr, env.AdapterDeviceID) &&
		isHardwareNvidiaGL(env.GLVendor, env.GLRenderer) {
		return FramelessModeNativeFrame
	}

	return FramelessModePopupCompat
}

func isDiscreteNvidiaAdapter(_, deviceStr, deviceID string) bool {
	id := strings.ToLower(strings.TrimSpace(deviceID))
	desc := strings.ToLower(strings.TrimSpace(deviceStr))
	if !strings.Contains(id, "ven_10de") && !strings.Contains(desc, "nvidia") {
		return false
	}
	for _, tok := range nonDiscreteNvidiaAdapterTokens {
		if strings.Contains(id, tok) || strings.Contains(desc, tok) {
			return false
		}
	}
	return true
}

func isHardwareNvidiaGL(vendor, renderer string) bool {
	v := strings.ToLower(strings.TrimSpace(vendor))
	r := strings.ToLower(strings.TrimSpace(renderer))
	if !strings.Contains(v, "nvidia") && !strings.Contains(r, "nvidia") {
		return false
	}
	for _, tok := range nonHardwareNvidiaGLTokens {
		if strings.Contains(v, tok) || strings.Contains(r, tok) {
			return false
		}
	}
	return true
}
