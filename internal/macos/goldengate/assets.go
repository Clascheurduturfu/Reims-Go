package goldengate

import _ "embed"

//go:embed assets/reims_amd_unified_layer.rs
var amdLayerSource []byte

//go:embed assets/VkLayer_reims_amd_unified.json
var amdLayerManifest []byte

//go:embed assets/ReimsTools.iso
var reimsToolsISO []byte
