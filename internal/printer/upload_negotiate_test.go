package printer

import "testing"

func TestNegotiatedChunkLengths(t *testing.T) {
	got, err := NegotiatedChunkLengths(99376, 1048576, 1)
	if err != nil || len(got) != 1 || got[0] != 99376 {
		t.Fatalf("got %v err %v", got, err)
	}
	got, err = NegotiatedChunkLengths(99376, 4096, 25)
	if err != nil || len(got) != 25 || got[0] != 4096 || got[24] != 99376-24*4096 {
		t.Fatalf("got %v err %v", got, err)
	}
}

func TestNegotiatedChunkLengthsRejectsInvalid(t *testing.T) {
	cases := []struct {
		size, maxLen int64
		totalSeq     int
	}{
		{10, 0, 1},
		{10, -1, 1},
		{10, UploadMaxLenBound + 1, 1},
		{10, 8, 1},
		{10, 8, 3},
		{10, 8, -1},
	}
	for _, tc := range cases {
		if _, err := NegotiatedChunkLengths(tc.size, tc.maxLen, tc.totalSeq); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}
