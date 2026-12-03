package main

import (
	"fmt"
	"io"
	"strings"
)

type ValueType int

const (
	SimpleString ValueType = iota
	Error
	Integer
	BulkString
	Array
	NullBulkString
	NullArray
)

type RESPValue struct {
	Type  ValueType
	Str   string
	Int   int64
	Array []RESPValue
}

func Simple(s string) RESPValue {
	return RESPValue{
		Type: SimpleString,
		Str:  s,
	}
}

func ErrorValue(s string) RESPValue {
	return RESPValue{
		Type: Error,
		Str:  s,
	}
}

func IntegerValue(n int64) RESPValue {
	return RESPValue{
		Type: Integer,
		Int:  n,
	}
}

func Bulk(s string) RESPValue {
	return RESPValue{
		Type: BulkString,
		Str:  s,
	}
}

func ArrayValue(items ...RESPValue) RESPValue {
	return RESPValue{
		Type:  Array,
		Array: items,
	}
}

func NullBulk() RESPValue {
	return RESPValue{
		Type: NullBulkString,
	}
}

func NullArrayValue() RESPValue {
	return RESPValue{
		Type: NullArray,
	}
}

func writeRESP(w io.Writer, v RESPValue) error {
	switch v.Type {
	case SimpleString:
		if strings.ContainsAny(v.Str, "\r\n") {
			return fmt.Errorf("simple string contains CR or LF")
		}
		_, err := fmt.Fprintf(w, "+%s\r\n", v.Str)
		return err

	case Error:
		if strings.ContainsAny(v.Str, "\r\n") {
			return fmt.Errorf("error string contains CR or LF")
		}
		_, err := fmt.Fprintf(w, "-%s\r\n", v.Str)
		return err

	case Integer:
		_, err := fmt.Fprintf(w, ":%d\r\n", v.Int)
		return err

	case BulkString:
		if _, err := fmt.Fprintf(w, "$%d\r\n", len(v.Str)); err != nil {
			return err
		}

		if _, err := io.WriteString(w, v.Str); err != nil {
			return err
		}

		_, err := io.WriteString(w, "\r\n")
		return err

	case Array:
		if _, err := fmt.Fprintf(w, "*%d\r\n", len(v.Array)); err != nil {
			return err
		}

		for _, item := range v.Array {
			if err := writeRESP(w, item); err != nil {
				return err
			}
		}

		return nil

	case NullBulkString:
		_, err := io.WriteString(w, "$-1\r\n")
		return err

	case NullArray:
		_, err := io.WriteString(w, "*-1\r\n")
		return err

	default:
		return fmt.Errorf("unsupported RESP type: %d", v.Type)
	}
}
