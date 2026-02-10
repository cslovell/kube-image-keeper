package internal

import (
	"testing"

	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/types"
)

func TestNamespacedNameArrayFlags(t *testing.T) {
	tests := []struct {
		name     string
		inputs   []string
		expected []types.NamespacedName
		wantErr  bool
	}{
		{
			name:   "Valid single value",
			inputs: []string{"default/my-secret"},
			expected: []types.NamespacedName{
				{Namespace: "default", Name: "my-secret"},
			},
		},
		{
			name:   "Valid multiple calls",
			inputs: []string{"ns1/s1", "ns2/s2"},
			expected: []types.NamespacedName{
				{Namespace: "ns1", Name: "s1"},
				{Namespace: "ns2", Name: "s2"},
			},
		},
		{
			name:   "Namespace with hyphens",
			inputs: []string{"kube-system/pull-secret"},
			expected: []types.NamespacedName{
				{Namespace: "kube-system", Name: "pull-secret"},
			},
		},
		{
			name:    "No slash",
			inputs:  []string{"my-secret"},
			wantErr: true,
		},
		{
			name:    "Empty namespace",
			inputs:  []string{"/my-secret"},
			wantErr: true,
		},
		{
			name:    "Empty name",
			inputs:  []string{"default/"},
			wantErr: true,
		},
		{
			name:   "Multiple slashes",
			inputs: []string{"ns/name/extra"},
			expected: []types.NamespacedName{
				{Namespace: "ns", Name: "name/extra"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			var flags NamespacedNameArrayFlags

			var lastErr error
			for _, input := range tt.inputs {
				if err := flags.Set(input); err != nil {
					lastErr = err
					break
				}
			}

			if tt.wantErr {
				g.Expect(lastErr).ToNot(BeNil())
			} else {
				g.Expect(lastErr).To(BeNil())
				g.Expect([]types.NamespacedName(flags)).To(Equal(tt.expected))
			}
		})
	}

	t.Run("String round-trip", func(t *testing.T) {
		g := NewWithT(t)
		var flags NamespacedNameArrayFlags
		g.Expect(flags.Set("ns1/s1")).To(Succeed())
		g.Expect(flags.Set("ns2/s2")).To(Succeed())
		g.Expect(flags.String()).To(Equal("ns1/s1,ns2/s2"))
	})
}
