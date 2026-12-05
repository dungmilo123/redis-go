package main

import "strings"

type Session struct {
	server  *Server
	inMulti bool
	queue   [][]string
	abort   bool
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
		sess.abort = false
		return Simple("OK")

	case "DISCARD":
		if !sess.inMulti {
			return ErrorValue("ERR DISCARD without MULTI")
		}
		sess.resetSession()
		return Simple("OK")

	case "EXEC":
		if !sess.inMulti {
			return ErrorValue("ERR EXEC without MULTI")
		}
		dirty := sess.abort
		curQueue := sess.queue
		sess.resetSession()
		// multi already have an error command
		if dirty {
			return ErrorValue("EXECABORT Transaction discarded because of previous errors.")
		}
		reply := sess.server.SubmitBatch(curQueue)
		return reply

	default:
		if sess.inMulti {
			respond, valid := checkCommand(args)
			if !valid {
				sess.abort = true
				return respond
			}
			sess.queue = append(sess.queue, args)
			return Simple("QUEUED")
		}
		return sess.server.Await(sess.server.Submit(args))
	}
}

func (sess *Session) resetSession() {
	sess.inMulti = false
	sess.queue = nil
	sess.abort = false
}
