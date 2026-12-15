package web

import _ "embed"

// SharedTypes is the declaration file for the browser SDK.
//go:embed shared.d.ts
var SharedTypes []byte
