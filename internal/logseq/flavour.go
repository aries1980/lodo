package logseq

// Flavour names which graph API the adapter speaks. The file-based graph
// is Logseq OG; the DB graph is Logseq DB 2.x. Auto detects unambiguous
// response shapes and refuses writes while the shape is unknown.
const (
	FlavourAuto = "auto"
	FlavourFile = "file"
	FlavourDB   = "db"
)

// Backend ids name the Logseq adapters in run.Source.Backend for
// diagnostics and probe messages. Keep backends are separate (keep.*).
const (
	BackendFile = "logseq"
	BackendDB   = "logseq-db"
)

// BackendForFlavour maps a configured flavour to its probe backend id.
// Auto uses the file id for the initial probe; the client detects response
// shapes separately before allowing writes.
func BackendForFlavour(flavour string) string {
	if flavour == FlavourDB {
		return BackendDB
	}
	return BackendFile
}

// IsDBBackend reports whether a source backend is the DB graph adapter.
func IsDBBackend(backend string) bool {
	return backend == BackendDB
}
