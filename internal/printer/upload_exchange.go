package printer

import (
	"context"
	"fmt"
	"time"

	"github.com/gorilla/websocket"
)

// TextSocket is the WebSocket read and write surface used by the upload exchange.
// The production translated CLI dials this through DialUpload.
type TextSocket interface {
	WriteMessage(messageType int, data []byte) error
	ReadMessage() (messageType int, data []byte, err error)
	Close() error
}

// ExchangeUpload runs the count-0 fileUpload conversation against conn.
// Count 0 is the observed initialization that skipped the print start and still
// left printer status 5 until a power cycle. existing names are refused before
// any write. approved must be true. This function does not open a network connection.
func ExchangeUpload(ctx context.Context, approved bool, conn TextSocket, name string, file []byte, existing []string) (err error) {
	if err = ctx.Err(); err != nil {
		return canceled(err)
	}
	if !approved {
		return &Error{Kind: KindConfig, Op: "upload", Err: fmt.Errorf("upload was not approved")}
	}
	for _, have := range existing {
		if have == name {
			return &Error{Kind: KindLocal, Op: "upload", Err: fmt.Errorf("name %q is already present", name)}
		}
	}
	wrote := false
	completed := false
	defer func() {
		if !wrote {
			return
		}
		// Close-handshake results stay distinct from the upload acknowledgement.
		// A failed handshake does not replace a completed exchange.
		_ = CloseUploadSocket(ctx, conn, completed)
	}()
	wrote = true
	if err = conn.WriteMessage(websocket.TextMessage, []byte(UploadInitText)); err != nil {
		return err
	}
	if _, err := readUploadAck(ctx, conn, -1, false); err != nil {
		return err
	}
	declare, err := DeclareText(name, int64(len(file)))
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return canceled(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(declare)); err != nil {
		return err
	}
	ack, err := readUploadAck(ctx, conn, -2, true)
	if err != nil {
		return err
	}
	if ack.TotalSeq == nil || ack.MaxLen == nil {
		return &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("declaration ack missing totalSeq or maxLen")}
	}
	lengths, err := ChunkLengths(int64(len(file)), *ack.MaxLen)
	if err != nil {
		return err
	}
	if len(lengths) != *ack.TotalSeq {
		return &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("totalSeq %d, chunk count %d", *ack.TotalSeq, len(lengths))}
	}
	offset := 0
	for i, n := range lengths {
		msg, err := ChunkMessage(i+1, file[offset:offset+int(n)])
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return canceled(err)
		}
		if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			return err
		}
		chunk, err := readUploadAck(ctx, conn, i+1, true)
		if err != nil {
			return err
		}
		if chunk.TotalSeq == nil || *chunk.TotalSeq != *ack.TotalSeq {
			return &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("chunk %d totalSeq", i+1)}
		}
		offset += int(n)
	}
	if offset != len(file) {
		return &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("sent %d of %d", offset, len(file))}
	}
	completed = true
	return nil
}

// CheckedUpload runs one count-0 exchange and then compares downloaded with file.
// A failed exchange is returned as-is and is not retried. downloaded is ignored
// when the exchange fails. This function does not open a network connection.
func CheckedUpload(ctx context.Context, approved bool, conn TextSocket, name string, file []byte, existing []string, downloaded []byte) (string, error) {
	if err := ExchangeUpload(ctx, approved, conn, name, file, existing); err != nil {
		return "", err
	}
	return CompareContent(file, downloaded)
}

// RehearseUploadFile reads path and runs one checked count-0 exchange.
// It does not dial a printer. The caller supplies the socket and the downloaded bytes.
func RehearseUploadFile(ctx context.Context, approved bool, conn TextSocket, path, name string, existing []string, downloaded []byte) (string, error) {
	body, err := ReadUploadFile(path)
	if err != nil {
		return "", err
	}
	return CheckedUpload(ctx, approved, conn, name, body, existing, downloaded)
}

func readUploadAck(ctx context.Context, conn TextSocket, wantSeq int, wantTotal bool) (UploadAck, error) {
	if err := ctx.Err(); err != nil {
		return UploadAck{}, canceled(err)
	}
	kind, raw, err := conn.ReadMessage()
	if err != nil {
		return UploadAck{}, err
	}
	if kind != websocket.TextMessage {
		return UploadAck{}, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("ack is not a text message")}
	}
	ack, err := ParseUploadAck(raw, wantSeq)
	if err != nil {
		return UploadAck{}, err
	}
	if wantTotal && ack.TotalSeq == nil {
		return UploadAck{}, &Error{Kind: KindProtocol, Op: "upload", Raw: raw, Err: fmt.Errorf("seq %d missing totalSeq", wantSeq)}
	}
	return ack, nil
}

func canceled(err error) error {
	return &Error{Kind: KindCanceled, Op: "upload", Err: err}
}

// DialUpload opens ws://host:port/ws_api for one count-0 upload. The caller
// closes the socket after the exchange. Cancelling ctx closes the connection.
func DialUpload(ctx context.Context, host string, port int, timeout time.Duration) (*websocket.Conn, error) {
	session, err := NewWS(host, port, timeout)
	if err != nil {
		return nil, err
	}
	conn, resp, dialErr := session.dialer.DialContext(ctx, session.url, nil)
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if dialErr != nil {
		return nil, &Error{Kind: classifyTransport(ctx, dialErr), Op: "upload", URL: session.url, Err: dialErr}
	}
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()
	return conn, nil
}
