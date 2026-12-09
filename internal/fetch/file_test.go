package fetch

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadFileLongLine(t *testing.T) {
	long := strings.Repeat("x", 5000)
	in := "1.1.1.1:80\n" + long + "\n2.2.2.2:80\n"
	res, err := ReadList(strings.NewReader(in), 100)
	require.NoError(t, err)
	assert.Len(t, res.Valid, 2)
	require.Len(t, res.Bad, 1)
	assert.LessOrEqual(t, len(res.Bad[0]), 200)
}

func TestReadFileLongLineAtEOF(t *testing.T) {
	in := "1.1.1.1:80\n" + strings.Repeat("y", 9000)
	res, err := ReadList(strings.NewReader(in), 100)
	require.NoError(t, err)
	assert.Len(t, res.Valid, 1)
	assert.Len(t, res.Bad, 1)
}

func TestReadFileBOMCRLF(t *testing.T) {
	in := "\ufeff1.1.1.1:80\r\n2.2.2.2:80\r\n3.3.3.3:80\r\n"
	res, err := ReadList(strings.NewReader(in), 100)
	require.NoError(t, err)
	assert.Len(t, res.Valid, 3)
	assert.Empty(t, res.Bad)
}

func TestReadFileBinary(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0, 1, 2}, 100)...)
	_, err := ReadList(bytes.NewReader(png), 100)
	assert.ErrorIs(t, err, ErrNotText)
}

func TestReadFileTooLarge(t *testing.T) {
	in := strings.Repeat("1.1.1.1:80\n", MaxBytes/11+10)
	_, err := ReadList(strings.NewReader(in), 100)
	assert.ErrorIs(t, err, ErrTooLarge)
}
