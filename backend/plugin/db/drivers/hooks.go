package drivers

import (
	"context"
	"io"

	metadatapb "github.com/bytebase/omni/metadata"
	"google.golang.org/protobuf/proto"
)

func elasticsearchPing(ctx context.Context, d *Driver) error {
	if err := d.Driver.Ping(ctx); err != nil {
		return openSearchConnectionError(d.config.DataSource, err)
	}
	return nil
}

// dumpWithout leaves out the schema the product keeps prior backups in, since a
// dump restores the user's database.
func dumpWithout(backupSchema string) func(context.Context, *Driver, io.Writer, *metadatapb.DatabaseSchemaMetadata) error {
	return func(ctx context.Context, d *Driver, out io.Writer, metadata *metadatapb.DatabaseSchemaMetadata) error {
		return d.Driver.Dump(ctx, out, withoutSchema(metadata, backupSchema))
	}
}

// withoutSchema returns a copy of metadata without the named schema.
func withoutSchema(metadata *metadatapb.DatabaseSchemaMetadata, name string) *metadatapb.DatabaseSchemaMetadata {
	if metadata == nil {
		return nil
	}
	filtered := proto.CloneOf(metadata)
	schemas := filtered.Schemas[:0]
	for _, schema := range filtered.Schemas {
		if schema.Name != name {
			schemas = append(schemas, schema)
		}
	}
	filtered.Schemas = schemas
	return filtered
}
