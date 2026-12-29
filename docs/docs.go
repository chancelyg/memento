// Package docs embeds the documents the program shows to its owner.
package docs

import _ "embed"

// Writing is the writing guide, shown in the administration under 写作指南.
//
//go:embed writing.md
var Writing []byte
