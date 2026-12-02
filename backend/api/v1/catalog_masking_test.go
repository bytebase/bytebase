package v1

import (
	"encoding/json"
	"testing"

	cosmosanalysis "github.com/bytebase/omni/cosmosdb/analysis"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestGetFirstSemanticTypeInPath(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		path         cosmosanalysis.FieldPath
		objectSchema *storepb.ObjectSchema
		want         string
	}{
		{
			path: cosmosanalysis.FieldPath{cosmosanalysis.ItemSelector("container"), cosmosanalysis.ItemSelector("a")},
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"a": {
								SemanticType: "st-a",
								Type:         storepb.ObjectSchema_STRING,
							},
						},
					},
				},
			},
			want: "st-a",
		},
		{
			path: cosmosanalysis.FieldPath{cosmosanalysis.ItemSelector("container"), cosmosanalysis.ItemSelector("a"), cosmosanalysis.ItemSelector("b"), cosmosanalysis.ArraySelector("1", 1), cosmosanalysis.ItemSelector("c")},
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"a": {
								Type: storepb.ObjectSchema_OBJECT,
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{
											"b": {
												Type:         storepb.ObjectSchema_ARRAY,
												SemanticType: "st-b",
												Kind: &storepb.ObjectSchema_ArrayKind_{
													ArrayKind: &storepb.ObjectSchema_ArrayKind{
														Kind: &storepb.ObjectSchema{
															Type: storepb.ObjectSchema_OBJECT,
															Kind: &storepb.ObjectSchema_StructKind_{
																StructKind: &storepb.ObjectSchema_StructKind{
																	Properties: map[string]*storepb.ObjectSchema{
																		"c": {
																			Type:         storepb.ObjectSchema_STRING,
																			SemanticType: "st-c",
																		},
																	},
																},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
			want: "st-c",
		},
		{
			path: cosmosanalysis.FieldPath{cosmosanalysis.ItemSelector("container"), cosmosanalysis.ItemSelector("a"), cosmosanalysis.ItemSelector("c")},
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"a": {
								Type: storepb.ObjectSchema_OBJECT,
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{
											"b": {
												Type:         storepb.ObjectSchema_STRING,
												SemanticType: "st-b",
											},
										},
									},
								},
							},
						},
					},
				},
			},
			want: "",
		},
	}

	for _, tc := range testCases {
		require.Equal(t, tc.want, getFirstSemanticTypeInPath(tc.path, tc.objectSchema))
	}
}

func TestWalkAndMaskJSON(t *testing.T) {
	t.Parallel()
	innerMasker, err := masker.NewInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 1, 1, "*")
	require.NoError(t, err)

	type testCase struct {
		description          string
		input                string
		fieldPaths           map[string][]cosmosanalysis.FieldPath
		objectSchema         *storepb.ObjectSchema
		semanticTypeToMasker map[string]masker.Masker
		want                 string
	}

	testCases := []testCase{
		{
			description: "empty object",
			input:       `{}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"ssn": {
								SemanticType: "PII-SSN",
								Type:         storepb.ObjectSchema_STRING,
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{},
			want:                 `{}`,
		},
		{
			description:          "no semantic type",
			input:                `{"name": "John"}`,
			objectSchema:         &storepb.ObjectSchema{},
			semanticTypeToMasker: map[string]masker.Masker{},
			want:                 `{"name": "John"}`,
		},
		{
			description: "mask the outest semantic type",
			input:       `{"name": "John", "ssn": "123-45-6789"}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"ssn": {
								SemanticType: "PII-SSN",
								Type:         storepb.ObjectSchema_STRING,
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"PII-SSN": masker.NewFullMasker("******"),
			},
			want: `{"name": "John", "ssn": "******"}`,
		},
		{
			description: "mask the inner semantic type",
			input:       `{"name": "John", "information": {"ssn": "123-45-6789"}}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"information": {
								Type: storepb.ObjectSchema_OBJECT,
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{
											"ssn": {
												Type:         storepb.ObjectSchema_STRING,
												SemanticType: "PII-SSN",
											},
										},
									},
								},
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"PII-SSN": masker.NewFullMasker("******"),
			},
			want: `{"name": "John", "information": {"ssn": "******"}}`,
		},
		{
			description: "an object field holding an array masks each item",
			input:       `{"name": "John", "information": [{"ssn": "123-45-6789"}, [{"ssn": "987-65-4321"}]]}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"information": {
								Type: storepb.ObjectSchema_OBJECT,
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{
											"ssn": {
												Type:         storepb.ObjectSchema_STRING,
												SemanticType: "PII-SSN",
											},
										},
									},
								},
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"PII-SSN": masker.NewFullMasker("******"),
			},
			want: `{"name": "John", "information": [{"ssn": "******"}, [{"ssn": "******"}]]}`,
		},
		{
			description: "tagged root replaces each field value directly",
			input:       `{"name": "John", "information": {"ssn": "123-45-6789"}}`,
			objectSchema: &storepb.ObjectSchema{
				Type:         storepb.ObjectSchema_OBJECT,
				SemanticType: "SSN",
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"SSN": masker.NewFullMasker("******"),
			},
			want: `{"name": "******", "information": "******"}`,
		},
		{
			description: "Mask the array",
			input:       `{"name": "John", "information": ["123-45-6789", "987-65-4321"]}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"information": {
								Type: storepb.ObjectSchema_ARRAY,
								Kind: &storepb.ObjectSchema_ArrayKind_{
									ArrayKind: &storepb.ObjectSchema_ArrayKind{
										Kind: &storepb.ObjectSchema{
											Type:         storepb.ObjectSchema_STRING,
											SemanticType: "SSN",
										},
									},
								},
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"SSN": masker.NewFullMasker("******"),
			},
			want: `{"name": "John", "information": ["******", "******"]}`,
		},
		{
			description: "tagged field with object value is replaced directly",
			input:       `{"name": "John", "address": {"street": "123 Main St", "city": "NYC"}}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"address": {
								Type:         storepb.ObjectSchema_OBJECT,
								SemanticType: "PII",
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{
											"street": {Type: storepb.ObjectSchema_STRING},
											"city":   {Type: storepb.ObjectSchema_STRING},
										},
									},
								},
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"PII": masker.NewFullMasker("******"),
			},
			want: `{"name": "John", "address": "******"}`,
		},
		{
			description: "tagged field with array value is replaced directly",
			input:       `{"name": "John", "tags": ["tag1", "tag2", "tag3"]}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"tags": {
								Type:         storepb.ObjectSchema_ARRAY,
								SemanticType: "PII",
								Kind: &storepb.ObjectSchema_ArrayKind_{
									ArrayKind: &storepb.ObjectSchema_ArrayKind{
										Kind: &storepb.ObjectSchema{
											Type: storepb.ObjectSchema_STRING,
										},
									},
								},
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"PII": masker.NewFullMasker("******"),
			},
			want: `{"name": "John", "tags": "******"}`,
		},
		{
			description: "tagged field with object value is masked as opaque JSON string for non-full masker",
			input:       `{"name": "John", "address": {"street": "123 Main St", "city": "NYC"}}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"address": {
								Type:         storepb.ObjectSchema_OBJECT,
								SemanticType: "PII",
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{
											"street": {Type: storepb.ObjectSchema_STRING},
											"city":   {Type: storepb.ObjectSchema_STRING},
										},
									},
								},
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"PII": innerMasker,
			},
			want: `{"name": "John", "address": "{***********************************}"}`,
		},
		{
			description: "tagged field with array value is masked as opaque JSON string for non-full masker",
			input:       `{"name": "John", "tags": ["tag1", "tag2"]}`,
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"tags": {
								Type:         storepb.ObjectSchema_ARRAY,
								SemanticType: "PII",
								Kind: &storepb.ObjectSchema_ArrayKind_{
									ArrayKind: &storepb.ObjectSchema_ArrayKind{
										Kind: &storepb.ObjectSchema{
											Type: storepb.ObjectSchema_STRING,
										},
									},
								},
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"PII": innerMasker,
			},
			want: `{"name": "John", "tags": "[*************]"}`,
		},
		{
			description: "mask following the field paths",
			input: `{
    "firstName": "John",
    "address": {
        "street": "123 Main St"
    },
    "creditCard": {
        "number": "4111-1111-1111-1111"
    }
}`,
			fieldPaths: map[string][]cosmosanalysis.FieldPath{
				"firstName": {{cosmosanalysis.ItemSelector("container"), cosmosanalysis.ItemSelector("firstName")}},
				"street":    {{cosmosanalysis.ItemSelector("container"), cosmosanalysis.ItemSelector("address"), cosmosanalysis.ItemSelector("street")}},
				"number":    {{cosmosanalysis.ItemSelector("container"), cosmosanalysis.ItemSelector("creditCard"), cosmosanalysis.ItemSelector("number")}},
			},
			objectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"address": {
								Type:         storepb.ObjectSchema_OBJECT,
								SemanticType: "PII",
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{},
									},
								},
							},
							"creditCard": {
								Type: storepb.ObjectSchema_OBJECT,
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{
											"number": {
												Type:         storepb.ObjectSchema_STRING,
												SemanticType: "PII",
											},
										},
									},
								},
							},
						},
					},
				},
			},
			semanticTypeToMasker: map[string]masker.Masker{
				"PII": masker.NewFullMasker("******"),
			},
			want: `{
    "firstName": "John",
    "address": "******",
    "creditCard": {
        "number": "******"
    }
}`,
		},
	}

	for _, tc := range testCases {
		var input map[string]any
		err := json.Unmarshal([]byte(tc.input), &input)
		require.NoError(t, err, tc.description)

		got, err := walkAndMaskJSON(input, tc.fieldPaths, tc.objectSchema, tc.semanticTypeToMasker)
		require.NoError(t, err, tc.description)

		output, err := json.Marshal(got)
		require.NoError(t, err, tc.description)

		require.NoError(t, err, tc.description)
		require.JSONEqf(t, tc.want, string(output), tc.description)
	}
}

func TestWalkAndMaskJSONRecursiveSemanticTypeMasksJSONContainerAsString(t *testing.T) {
	t.Parallel()
	innerMasker, err := masker.NewInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 1, 1, "*")
	require.NoError(t, err)

	testCases := []struct {
		description  string
		input        string
		objectSchema *storepb.ObjectSchema
		want         string
	}{
		{
			description: "root object semantic type is masked as opaque JSON string",
			input:       `{"street": "123 Main St", "city": "NYC"}`,
			objectSchema: &storepb.ObjectSchema{
				Type:         storepb.ObjectSchema_OBJECT,
				SemanticType: "PII",
				Kind: &storepb.ObjectSchema_StructKind_{
					StructKind: &storepb.ObjectSchema_StructKind{
						Properties: map[string]*storepb.ObjectSchema{
							"street": {Type: storepb.ObjectSchema_STRING},
							"city":   {Type: storepb.ObjectSchema_STRING},
						},
					},
				},
			},
			want: `"{***********************************}"`,
		},
		{
			description: "root array semantic type is masked as opaque JSON string",
			input:       `["tag1", "tag2"]`,
			objectSchema: &storepb.ObjectSchema{
				Type:         storepb.ObjectSchema_ARRAY,
				SemanticType: "PII",
				Kind: &storepb.ObjectSchema_ArrayKind_{
					ArrayKind: &storepb.ObjectSchema_ArrayKind{
						Kind: &storepb.ObjectSchema{
							Type: storepb.ObjectSchema_STRING,
						},
					},
				},
			},
			want: `"[*************]"`,
		},
	}

	for _, tc := range testCases {
		var input any
		err := json.Unmarshal([]byte(tc.input), &input)
		require.NoError(t, err, tc.description)

		got, err := walkAndMaskJSONRecursive(input, tc.objectSchema, map[string]masker.Masker{
			"PII": innerMasker,
		})
		require.NoError(t, err, tc.description)

		output, err := json.Marshal(got)
		require.NoError(t, err, tc.description)

		require.JSONEqf(t, tc.want, string(output), tc.description)
	}
}
