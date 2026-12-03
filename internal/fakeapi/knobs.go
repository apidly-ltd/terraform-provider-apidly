package fakeapi

// SetApproveAfterPolls changes ApproveAfterPolls while requests may be in flight (a plain write would race with them).
func (f *Fake) SetApproveAfterPolls(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ApproveAfterPolls = n
}
