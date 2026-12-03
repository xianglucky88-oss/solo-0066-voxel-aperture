package workbench

import (
	"errors"
	"fmt"
)

var errStaleVersion = errors.New("样品版本已变化，请刷新后重试")

// preview computes the candidate mask from the live body, renders both frames
// and stores the fingerprint of the single open preview.
func (s *session) preview(req previewRequest) (string, [][]byte, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.current
	if cur == nil {
		return "", nil, 0, errNoSample
	}
	if req.Version != cur.version {
		return "", nil, 0, errStaleVersion
	}
	mask := candidateMask(cur.volume(), req.Cleanup.Frames, req.Clip)
	previews, err := selectionPreviews(cur.volume(), mask, req.Cleanup.Frames, req.Clip, req.Resolution)
	if err != nil {
		return "", nil, 0, err
	}
	print := selector(*cur, req.Cleanup.Frames, req.Clip)
	cur.pending = print
	return print, previews, candidateCount(mask), nil
}

func selectionPreviews(v volume, mask []bool, frames []frameSpec, clip float64, resolution int) ([][]byte, error) {
	out := make([][]byte, 0, len(frames))
	for _, f := range frames {
		png, err := pngBytes(selectionPreview(v, mask, f, frameClip(f, clip), resolution))
		if err != nil {
			return nil, fmt.Errorf("生成取景预览失败：%w", err)
		}
		out = append(out, png)
	}
	return out, nil
}
