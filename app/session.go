package main

import "strings"

type Session struct {
	server  *Server
	inMulti bool
	queue   [][]string
}

func NewSession(server *Server) *Session {
	return &Session{
		server: server,
	}
}

// ProcessCommand handles one parsed command, may queue, execute, or manage transaction state. Called from handleConn on each RESP frame
func (sess *Session) ProcessCommand(args []string) RESPValue {
	if len(args) == 0 {
		return ErrorValue("ERR empty command")
	}

	switch strings.ToUpper(args[0]) {
	case "MULTI":
		if sess.inMulti {
			return ErrorValue("ERR MULTI calls can not be nested")
		}
		sess.inMulti = true
		sess.queue = nil
		return Simple("OK")

	case "DISCARD":
		if !sess.inMulti {
			return ErrorValue("ERR DISCARD without MULTI")
		}
		sess.inMulti = false
		sess.queue = nil
		return Simple("OK")

	case "EXEC":
		if !sess.inMulti {
			return ErrorValue("ERR EXEC without MULTI")
		}
		reply := sess.server.SubmitBatch(sess.queue)
		sess.inMulti = false
		sess.queue = nil
		return reply

	default:
		if sess.inMulti {
			sess.queue = append(sess.queue, args)
			return Simple("QUEUED")
		}
		return sess.server.Await(sess.server.Submit(args))
	}
}
