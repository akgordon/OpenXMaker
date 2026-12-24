package printer

import "fmt"

// UploadMaxLenBound is the observed printer chunk maximum of 1048576 bytes.
const UploadMaxLenBound int64 = 1048576

// NegotiatedChunkLengths derives transmission chunks from the verified payload
// size and the printer-acknowledged maxLen and totalSeq. It does not send data.
func NegotiatedChunkLengths(size, maxLen int64, totalSeq int) ([]int64, error) {
	if maxLen <= 0 || maxLen > UploadMaxLenBound {
		return nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("negotiated maxLen %d is outside 1-%d", maxLen, UploadMaxLenBound)}
	}
	if totalSeq < 0 {
		return nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("negotiated totalSeq %d is negative", totalSeq)}
	}
	lengths, err := ChunkLengths(size, maxLen)
	if err != nil {
		return nil, err
	}
	if len(lengths) != totalSeq {
		return nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("totalSeq %d, chunk count %d", totalSeq, len(lengths))}
	}
	var covered int64
	for i, n := range lengths {
		if n <= 0 || n > maxLen {
			return nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("negotiated chunk %d length %d", i+1, n)}
		}
		covered += n
	}
	if covered != size {
		return nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("negotiated chunks cover %d of %d bytes", covered, size)}
	}
	return lengths, nil
}
