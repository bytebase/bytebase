package base

// MongoDBMaskableAPI categorizes MongoDB collection reads for masking behavior.
type MongoDBMaskableAPI int

const (
	MongoDBMaskableAPIUnsupported MongoDBMaskableAPI = iota
	MongoDBMaskableAPIFind
	MongoDBMaskableAPIFindOne
	MongoDBMaskableAPIUnsupportedRead
	MongoDBMaskableAPIAggregate
)

// MongoDBJoinedCollection records a $lookup or $graphLookup join extracted from an aggregate pipeline.
type MongoDBJoinedCollection struct {
	AsField    string // The output field name added to each document (the "as" argument).
	Collection string // The source collection being joined (the "from" argument).
}

// MongoDBNamespace names a collection or view a statement reads. An empty
// Database is the database the statement runs in.
type MongoDBNamespace struct {
	Database   string
	Collection string
}

// MongoDBAnalysis contains MongoDB statement data needed by masking checks.
type MongoDBAnalysis struct {
	API               MongoDBMaskableAPI
	Operation         string
	Collection        string
	PredicateFields   []string
	UnsupportedStage  string                    // First pipeline stage that prevents masking. Only set when API == MongoDBMaskableAPIUnsupportedRead for aggregate pipelines.
	JoinedCollections []MongoDBJoinedCollection // Join info extracted from $lookup and $graphLookup stages.
	Reads             []MongoDBNamespace        // Every collection or view the read names, one entry per occurrence (omni's StatementAnalysis.Reads).
}
