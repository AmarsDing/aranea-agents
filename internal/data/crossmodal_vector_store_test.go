package data

import (
	"math"
	"testing"
)

func TestCrossModalVectorStoreHelpers(t *testing.T) {
	if got := formatPGVectorLiteral([]float32{0.5, -0.25, float32(math.NaN())}); got != "[0.500000,-0.250000,0.000000]" {
		t.Fatalf("formatPGVectorLiteral = %q", got)
	}
	sim := cosineSimFloat32([]float32{1, 0, 0}, []float32{1, 0, 0})
	if math.Abs(sim-1.0) > 1e-6 {
		t.Fatalf("identical vector cosine = %v, want 1.0", sim)
	}
	if ortho := cosineSimFloat32([]float32{1, 0}, []float32{0, 1}); ortho != 0 {
		t.Fatalf("orthogonal vector cosine = %v, want 0", ortho)
	}
	if nilStore := NewCrossModalVectorStore(nil, "siglip2", nil); nilStore != nil {
		t.Fatalf("expected nil store for nil Data")
	}
}
