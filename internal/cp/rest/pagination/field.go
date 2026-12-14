package pagination

import (
	"encoding/binary"
	"io"
)

// WriteField writes a variable-length field as uvarint(len) || bytes so that adjacent
// MAC inputs cannot be shifted across a field boundary without changing the encoding.
func WriteField[T ~string | ~[]byte](w io.Writer, field T) {
	_, _ = w.Write(binary.AppendUvarint(nil, uint64(len(field))))
	_, _ = io.WriteString(w, string(field))
}
