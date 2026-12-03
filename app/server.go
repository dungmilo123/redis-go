package main

import "time"

type CommandRequest struct {
	Args []string
	Reply chan CommandResult
}

// A command can finish immediately or leave a client waiting on BLPOP
type CommandResult struct {
	Response RESPValue
	Waiter *Waiter //nil for normal response; non-nil means client must wait
	Deadline time.Time // zero -> wait forever
}

type Server struct {
	store *Store
	requests chan CommandRequest
}

func NewServer(store *Store) *Server{
	return &Server{
		store: store,
		requests: make(chan CommandRequest),
	}
}

// Run is the single execution goroutine. It must never block on I/O
func (s *Server) Run() {
	for request := range s.requests {
		result := executeCommand(s.store, request.Args)
		request.Reply <- result
	}
}

// Submit enqueues a command and waits for the loop's decision
// The reply channel is buffered (size 1) so a disconnected client can never stall the execution loop
func (s *Server) Submit(args []string) CommandResult {
	reply := make(chan CommandResult, 1)
	s.requests <- CommandRequest{Args: args, Reply: reply}
	return <- reply
}

// Await converts a result into a response, blocking the caller if needed.
// Hardcoded to BLPOP's [key, value] shape, generalise when BRPOP/BLMOVE arrive
func (s *Server) Await(result CommandResult) RESPValue{
	if result.Waiter == nil {
		return result.Response
	}

	r, found := s.store.WaitBLPop(result.Waiter, result.Deadline)
	if !found {
		return NullArrayValue()
	}
	return ArrayValue(Bulk(r.Key), Bulk(r.Value))
}