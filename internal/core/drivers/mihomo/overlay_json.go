package mihomo

import (
	"encoding/json"
)

// OverlayJSON converts a strict native YAML/JSON document to its semantic JSON
// form for explicitly trusted JS transforms. Reject non-JSON YAML values;
// comments and layout are intentionally not transferred when user applies JSON.
func OverlayJSON(raw []byte) ([]byte, error) {
	_, root, e := groupDocument(raw)
	if e != nil {
		return nil, e
	}
	value, e := yamlValue(root)
	if e != nil {
		return nil, e
	}
	return json.MarshalIndent(value, "", "  ")
}
