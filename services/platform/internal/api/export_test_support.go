package api

// Test support that has to live in the package.
//
// sensitiveOperations reads the embedded contract, which is what makes the
// audit obligation a line in a document rather than a call somebody
// remembers. A test asserting a new read is audited has to reach that
// reader, and the external test package cannot. This is the whole of the
// exposure: one function, no state, no behaviour of its own.

// SensitiveOperationsForTest answers which operations the contract
// declares auditable, indexed by operation id.
func SensitiveOperationsForTest() (map[string]bool, error) {
	return sensitiveOperations()
}
