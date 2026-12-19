package main

import "strings"

type Session struct {
	server  *Server
	inMulti bool
	queue   [][]string
	abort   bool
	watched map[string]uint64
}

func NewSession(server *Server) *Session {
	return &Session{
		server: server,
	}
}

// ProcessCommand handles one parsed command, may queue, execute, or manage transaction state. Called from handleConn on each RESP frame
func (sess *Session) ProcessCommand(args []string) RESPValue {
	if len(args) == 0 {
		return ErrorValue(ErrEmptyCommand.Error())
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
		curWatched := sess.watched
		sess.resetSession()
		// multi already have an error command
		if dirty {
			return ErrorValue("EXECABORT Transaction discarded because of previous errors.")
		}
		reply := sess.server.SubmitBatch(curQueue, curWatched)
		return reply

	case "WATCH":
		if len(args) < 2 {
			if sess.inMulti {
				sess.abort = true
			}
			return ErrorValue("ERR wrong number of arguments for 'watch' command")
		}
		if sess.inMulti {
			return ErrorValue("ERR WATCH inside MULTI is not allowed")
		}

		// a re-WATCH must not refreshed the current watched list version count
		requestToWatch := args[1:]
		var missing []string // key that are requested to watch but are not in the watched list
		for _, key := range requestToWatch {
			if _, exists := sess.watched[key]; !exists {
				missing = append(missing, key)
			}
		}
		// if no key is missing, skip the store call and return
		if len(missing) == 0 {
			return Simple("OK")
		}

		if sess.watched == nil {
			sess.watched = make(map[string]uint64)
		}
		// Capture versions in executor order, ahead of any command queued after this WATCH
		result := sess.server.SubmitWatch(missing)
		for key, curVersion := range result.Versions {
			sess.watched[key] = curVersion
		}
		return result.Response

	case "UNWATCH":
		if len(args) != 1 {
			if sess.inMulti {
				sess.abort = true
			}
			return ErrorValue("ERR wrong number of arguments for 'unwatch' command")
		}
		sess.watched = nil
		return Simple("OK")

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
		return sess.server.Execute(args)
	}
}

func (sess *Session) resetSession() {
	sess.inMulti = false
	sess.queue = nil
	sess.abort = false
	sess.watched = nil
}
