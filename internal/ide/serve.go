// Package ide is the editor transport behind `probe ide serve`: JSON-RPC 2.0 over stdio, one request per line and one response
// per request. Its methods are read-only and call the code the CLI runs. The scope, the threat model and what the transport
// will never do are in docs/proposals/ide-transport.md.
package ide

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// JSON-RPC 2.0 error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

// maxRequestBytes bounds one request line. A longer line is answered with an error and dropped, so a broken or hostile editor
// cannot make the process hold more than this for one request.
const maxRequestBytes = 2 << 20

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Serve reads requests from in, one JSON object per line, and writes one response line to out for each request that has an
// id. A line that is not JSON, or not a request object, gets an error response with a null id, and the next line is still
// read. A notification (no id) gets no response. Serve returns nil when in ends, which is how an editor stops it: it closes the
// pipe. It returns an error only when reading in or writing out fails.
func Serve(in io.Reader, out io.Writer) error {
	r := bufio.NewReaderSize(in, 64<<10)
	enc := json.NewEncoder(out)
	for {
		line, tooLong, err := readLine(r, maxRequestBytes)
		if tooLong || len(bytes.TrimSpace(line)) > 0 {
			if werr := answer(enc, line, tooLong); werr != nil {
				return werr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// readLine returns the next line of r without its line ending. A line longer than limit is not kept: tooLong is set, and the
// rest of the line is read and dropped, so the next call starts on the line after it. err is io.EOF when r has ended, which
// can be after a last line with no newline.
func readLine(r *bufio.Reader, limit int) (line []byte, tooLong bool, err error) {
	for {
		chunk, rerr := r.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > limit {
				tooLong = true
				line = nil
			} else {
				line = append(line, chunk...)
			}
		}
		if rerr == bufio.ErrBufferFull {
			continue
		}
		return bytes.TrimRight(line, "\r\n"), tooLong, rerr
	}
}

// answer handles one line of input and writes its response, if it has one.
func answer(enc *json.Encoder, line []byte, tooLong bool) error {
	if tooLong {
		return enc.Encode(failure(nil, codeInvalidRequest, "the request is larger than 2 MiB and was not read"))
	}
	if !json.Valid(line) {
		return enc.Encode(failure(nil, codeParseError, "parse error: the line is not JSON"))
	}
	if trimmed := bytes.TrimSpace(line); trimmed[0] != '{' {
		return enc.Encode(failure(nil, codeInvalidRequest, "invalid request: a request is a JSON object"))
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return enc.Encode(failure(nil, codeInvalidRequest, "invalid request: "+err.Error()))
	}
	if len(req.ID) == 0 {
		return nil // a notification: nothing is answered
	}
	if !validID(req.ID) {
		return enc.Encode(failure(nil, codeInvalidRequest, "invalid request: the id must be a string, a number or null"))
	}
	if req.JSONRPC != "2.0" {
		return enc.Encode(failure(req.ID, codeInvalidRequest, `invalid request: jsonrpc must be "2.0"`))
	}
	if req.Method == "" {
		return enc.Encode(failure(req.ID, codeInvalidRequest, "invalid request: method is required"))
	}
	m, ok := lookup(req.Method)
	if !ok {
		return enc.Encode(failure(req.ID, codeMethodNotFound, fmt.Sprintf("method not found: %.80q", req.Method)))
	}
	result, rpcErr := m.run(req.Params)
	if rpcErr != nil {
		return enc.Encode(response{JSONRPC: "2.0", ID: req.ID, Error: rpcErr})
	}
	return enc.Encode(response{JSONRPC: "2.0", ID: req.ID, Result: result})
}

// failure is an error response. A nil id is sent as null, which is what JSON-RPC wants when the request's id is unknown.
func failure(id json.RawMessage, code int, message string) response {
	return response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}

// validID reports whether a raw id is a JSON string, number or null: the three kinds JSON-RPC allows.
func validID(id json.RawMessage) bool {
	var v any
	if err := json.Unmarshal(id, &v); err != nil {
		return false
	}
	switch v.(type) {
	case string, float64, nil:
		return true
	}
	return false
}
