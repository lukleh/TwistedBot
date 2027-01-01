// Package data holds what tools/minecraft_data has generated from the official server.
package data

import _ "embed"

//go:embed minecraft.json.gz
var Minecraft []byte

//go:embed wire.json.gz
var Wire []byte

//go:embed know.json.gz
var Know []byte

//go:embed bodies.json
var Bodies []byte
