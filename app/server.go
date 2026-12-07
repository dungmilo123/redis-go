package main

import "time"

type CommandRequest struct {
	Args     []string
	Batch    [][]string // The command queue for the MULTI
	Exec     bool       // This request is an EXEC
	Reply    chan CommandResult
	Snapshot map[string]uint64 // key versions captured by WATCH
}

// A command can finish immediately or leave a client waiting on BLPOP
type CommandResult struct {
	Response RESPValue
	Waiter   *Waiter   // nil for normal response; non-nil means client must wait
	Deadline time.Time // zero -> wait forever
}

type Server struct {
	store    *Store
	requests chan CommandRequest
}

func NewServer(store *Store) *Server {
	return &Server{
		store:    store,
		requests: make(chan CommandRequest),
	}
}

// Run is the single execution goroutine. It must never block on I/O
func (s *Server) Run() {
	for request := range s.requests {
		if request.Exec {
			if s.store.SnapshotChanged(request.Snapshot) {
				// if the watched keys have changed, we must abort the transaction and return NullArrayValue()
				request.Reply <- CommandResult{Response: NullArrayValue()}
				continue
			}
			request.Reply <- s.executeBatch(request.Batch)
			continue
		}
		request.Reply <- executeCommand(s.store, request.Args, false)
	}
}

// Submit enqueues a command and waits for the loop's decision
// The reply channel is buffered (size 1) so a disconnected client can never stall the execution loop
func (s *Server) Submit(args []string) CommandResult {
	reply := make(chan CommandResult, 1)
	s.requests <- CommandRequest{Args: args, Reply: reply}
	return <-reply
}

// SubmitBatch enqueue multiple commands at once
// Return ArrayValue() for all replies
func (s *Server) SubmitBatch(queue [][]string, snapshot map[string]uint64) RESPValue {
	reply := make(chan CommandResult, 1)
	s.requests <- CommandRequest{Batch: queue, Exec: true, Reply: reply, Snapshot: snapshot}
	return (<-reply).Response
}

// executeBatch executes all command in batch, no other client's command can run in between
func (s *Server) executeBatch(queue [][]string) CommandResult {
	replies := make([]RESPValue, 0, len(queue))
	for _, command := range queue {
		result := executeCommand(s.store, command, true)
		replies = append(replies, result.Response)
	}
	return CommandResult{Response: ArrayValue(replies...)}
}

// Await converts a result into a response, blocking the caller if needed.
// Hardcoded to BLPOP's [key, value] shape, generalise when BRPOP/BLMOVE arrive
func (s *Server) Await(result CommandResult) RESPValue {
	if result.Waiter == nil {
		return result.Response
	}

	r, found := s.store.WaitBLPop(result.Waiter, result.Deadline)
	if !found {
		return NullArrayValue()
	}
	return ArrayValue(Bulk(r.Key), Bulk(r.Value))
}
