package overlayjs

import _ "embed"

// BuiltinMihomo is editable source for a deliberate preview in the isolated worker.
// Subscriptions cannot select, execute or persist JavaScript.
//
//go:embed loyalsoldier.js
var BuiltinMihomo string
