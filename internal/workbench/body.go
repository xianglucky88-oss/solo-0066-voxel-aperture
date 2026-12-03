package workbench

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// body is one immutable voxel set plus its dimensions. Copies always allocate,
// so a body handed to a render can never see a later edit.
type body struct {
	size   [3]int
	voxels []byte
}

func newBody(size [3]int, voxels []byte) body {
	return body{size, append([]byte(nil), voxels...)}
}

func (b body) digest() string {
	sum := sha256.Sum256(b.voxels)
	return fmt.Sprintf("%d/%d/%d/%s", b.size[0], b.size[1], b.size[2], hex.EncodeToString(sum[:]))
}

func (b body) volume() volume {
	return volume{b.size[0], b.size[1], b.size[2], b.voxels}
}
