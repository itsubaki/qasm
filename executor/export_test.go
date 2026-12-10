package executor

func CloneSession(s *Session) *Session {
	return &Session{
		executor: s.executor.clone(),
	}
}
