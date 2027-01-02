package templatesdata

import _ "embed"

// BuiltinCatalogJSON contains the optional curated template catalog shipped with GOPOD.
//
//go:embed catalog.json
var BuiltinCatalogJSON []byte
