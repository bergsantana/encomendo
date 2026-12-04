package config

// DevPersonalDataKey is the fixed key of the local and CI stacks, which seals
// the clients' CPFs and CNPJs there (ADR 0042). It is in the repository, so
// Load refuses it outside development and test.
const DevPersonalDataKey = "dev:ZGV2LW9ubHktcGVyc29uYWwtZGF0YS1rZXktMzJieXQ="

// personalKeyVars name the ring that seals the clients' documents: a ring of
// its own, so a leaked payment or shipping key opens no document.
var personalKeyVars = keyVars{keys: "PERSONAL_DATA_KEYS", currentID: "PERSONAL_DATA_KEY_ID"}

// personalData reads PERSONAL_DATA_KEYS and PERSONAL_DATA_KEY_ID, required
// in every environment: the API and the worker read customers and orders,
// and a stored document cannot be opened without them.
func (r *reader) personalData(env Environment) KeyRing {
	return r.keyRing(env, personalKeyVars)
}
