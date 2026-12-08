package v1

type bodyEnvelope[T any] struct{ Body T }

type (
	revisionPathInput struct {
		ID       string `path:"id"`
		Revision uint64 `path:"revision" minimum:"1"`
	}
	idInput struct {
		ID string `path:"id"`
	}
	revisionInputByID struct {
		ID      string `path:"id"`
		IfMatch string `header:"If-Match"`
	}
	replaceInput[T any] struct {
		ID      string `path:"id"`
		IfMatch string `header:"If-Match"`
		Body    T
	}
	createdOutput[T any] struct {
		Location string `header:"Location"`
		Body     T
	}
	cacheControlOutput[T any] struct {
		CacheControl string `header:"Cache-Control"`
		Body         T
	}
	locatedOutput[T any] struct {
		Location string `header:"Location"`
		ETag     string `header:"ETag"`
		Body     T
	}
	etagOutput[T any] struct {
		ETag string `header:"ETag"`
		Body T
	}
	itemsEnvelope[T any] struct {
		Body struct {
			Items []T `json:"items"`
		}
	}
	pageEnvelope[T any] struct {
		Body struct {
			Items  []T `json:"items"`
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		}
	}
)

func listItems[T any](items []T) []T {
	return append([]T{}, items...)
}

func mapSlice[In, Out any](items []In, convert func(In) Out) []Out {
	if items == nil {
		return nil
	}

	return mapItems(items, convert)
}

func mapItems[In, Out any](items []In, convert func(In) Out) []Out {
	out := make([]Out, len(items))
	for i, item := range items {
		out[i] = convert(item)
	}

	return out
}

func mapPtr[In, Out any](item *In, convert func(In) Out) *Out {
	if item == nil {
		return nil
	}

	out := convert(*item)

	return &out
}
