package storage

import (
	"strings"
	"testing"
)

// Deleting a video removes VideoPrefix and re-ingesting removes
// EmbeddingsPrefix, so an embedding outside either would outlive its frames.
func TestEmbeddingKey(t *testing.T) {
	key := EmbeddingKey(12, 7)
	if want := "videos/12/embeddings/000007.pt"; key != want {
		t.Errorf("key = %q, want %q", key, want)
	}
	if !strings.HasPrefix(key, VideoPrefix(12)) || !strings.HasPrefix(key, EmbeddingsPrefix(12)) {
		t.Errorf("%q is outside the video's prefixes", key)
	}
	if strings.HasPrefix(key, FramesPrefix(12)) {
		t.Errorf("%q is under the frames prefix", key)
	}
	if strings.HasPrefix(EmbeddingKey(1, 0), VideoPrefix(12)) || strings.HasPrefix(EmbeddingKey(123, 0), VideoPrefix(12)) {
		t.Error("another video's embedding is under this video's prefix")
	}
}

// Re-ingesting removes DepthPrefix and DepthMaskPrefix, and neither may hold
// the other's files.
func TestDepthKeys(t *testing.T) {
	d, m := DepthKey(12, 7), DepthMaskKey(12, 7)
	if want := "videos/12/depth/000007.png"; d != want {
		t.Errorf("depth key = %q, want %q", d, want)
	}
	if want := "videos/12/depth-mask/000007.png"; m != want {
		t.Errorf("mask key = %q, want %q", m, want)
	}
	if !strings.HasPrefix(d, DepthPrefix(12)) || !strings.HasPrefix(m, DepthMaskPrefix(12)) {
		t.Error("a depth key is outside its prefix")
	}
	if strings.HasPrefix(m, DepthPrefix(12)) || strings.HasPrefix(d, DepthMaskPrefix(12)) {
		t.Error("the depth and mask prefixes overlap")
	}
	if !strings.HasPrefix(DepthInfoKey(12), VideoPrefix(12)) {
		t.Error("depth.json is outside the video's prefix")
	}
}
