package richtext

import (
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// AttachmentScheme starts an inline image's destination: ![name](attachment:<id>) shows one of
// the same description's or message's attachments in the text. Other images show their alt text.
const AttachmentScheme = "attachment:"

// rawMD parses without the sanitizer, which would turn the images into their text.
var rawMD = goldmark.New(goldmark.WithExtensions(extension.GFM))

// ImageRefs lists, in order and without repeats, the attachments md shows inline. ok is false
// when an attachment image names something that isn't an attachment id.
func ImageRefs(md string) (ids []uuid.UUID, ok bool) {
	src := []byte(md)
	doc := rawMD.Parser().Parse(text.NewReader(src))
	ok = true
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		img, isImage := n.(*ast.Image)
		if !entering || !isImage {
			return ast.WalkContinue, nil
		}
		ref, found := strings.CutPrefix(string(img.Destination), AttachmentScheme)
		if !found {
			return ast.WalkContinue, nil
		}
		id, err := uuid.Parse(ref)
		if err != nil {
			ok = false
			return ast.WalkStop, nil
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
		return ast.WalkContinue, nil
	})
	if !ok {
		return nil, false
	}
	return ids, true
}
