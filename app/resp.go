package main

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const maxItems = 10_000
const maxBulkLen = 1_000_000

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(line, "\r\n") {
		return "", fmt.Errorf("expected CRLF")
	}
	return line[:len(line)-2], nil
}

func readCommand(r *bufio.Reader) ([]string, error) {
	header, err := readLine(r)
	if err != nil {
		return nil, err
	}

	if len(header) == 0 || header[0] != '*' {
		return nil, fmt.Errorf("expected array header starting with *")
	}

	n, err := strconv.Atoi(header[1:])
	if err != nil {
		return nil, fmt.Errorf("invalid item count: %w", err)
	}

	if n < 0 || n > maxItems {
		return nil, fmt.Errorf("item cound %d is out of range", n)
	}

	items := make([]string, n)

	for i := 0; i < n; i++ {
		header, err := readLine(r)
		if err != nil {
			return nil, err
		}
		if len(header) == 0 || header[0] != '$' {
			return nil, fmt.Errorf("item %d: expected bulk-string header starting with $", i)
		}

		length, err := strconv.Atoi(header[1:])
		if err != nil {
			return nil, fmt.Errorf("item %d: invalid length: %w", i, err)
		}
		if length < 0 || length > maxBulkLen {
			return nil, fmt.Errorf("item %d: length %d is out of range", i, length)
		}

		data := make([]byte, length)
		if _, err := io.ReadFull(r, data); err != nil {
			return nil, fmt.Errorf("item %d: reading data: %w", i, err)
		}

		crlf := make([]byte, 2)
		if _, err := io.ReadFull(r, crlf); err != nil {
			return nil, fmt.Errorf("item %d: reading terminator: %w", i, err)
		}
		if string(crlf) != "\r\n" {
			return nil, fmt.Errorf("item %d: expected CRLF after data", i)
		}

		items[i] = string(data)
	}
	return items, nil
}
