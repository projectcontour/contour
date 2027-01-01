package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateTimeoutNegative(t *testing.T) {
	assert.ErrorContains(t, validateTimeout("-1s"), "must not be negative")
	assert.NoError(t, validateTimeout("1s"))
}



