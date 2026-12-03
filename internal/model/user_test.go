package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUserIDValid(t *testing.T) {
	tests := []struct {
		id   UserID
		want bool
	}{
		{"3f2b8c1e-5d47-4a9b-8e21-0c6f7a9d4b10", true},
		{"00000000-0000-0000-0000-000000000000", true},
		{"", false},
		{"42", false},
		{"3F2B8C1E-5D47-4A9B-8E21-0C6F7A9D4B10", false},
		{"3f2b8c1e5d474a9b8e210c6f7a9d4b10", false},
		{"3f2b8c1e-5d47-4a9b-8e21-0c6f7a9d4b1", false},
		{"3f2b8c1e-5d47-4a9b-8e21-0c6f7a9d4b10 ", false},
		{"3f2b8c1e-5d47-4a9b-8e21-0c6f7a9d4b1g", false},
	}

	for _, tt := range tests {
		t.Run(string(tt.id), func(t *testing.T) {
			assert.Equal(t, tt.want, tt.id.Valid())
		})
	}
}
