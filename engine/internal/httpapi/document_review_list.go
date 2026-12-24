package httpapi

// reviewAnnotationListDefaultLimit and reviewAnnotationListMaxLimit bound the
// annotations returned by GET /api/v1/documents/{id}/review. The endpoint used
// to return every annotation of a document in one response; annotations are
// now served in keyset pages ordered by (created_at DESC, id DESC).
const (
	reviewAnnotationListDefaultLimit = 100
	reviewAnnotationListMaxLimit     = 200
)
