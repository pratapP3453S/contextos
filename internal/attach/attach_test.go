package attach

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFromPathTextImagePDFAndBinaryReject(t *testing.T) {
	dir := t.TempDir()

	// Text file.
	txtPath := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(txtPath, []byte("# Invoice Spec\nAdd rate limit.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	txt, err := FromPath(txtPath)
	if err != nil {
		t.Fatalf("text: %v", err)
	}
	if txt.Kind != "text" || txt.ApproxTokens() == 0 || !strings.Contains(txt.Chip(), "doc: spec.md") {
		t.Fatalf("bad text attachment: %+v chip=%s", txt, txt.Chip())
	}

	// PNG image (minimal header).
	imgPath := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(imgPath, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := FromPath(imgPath)
	if err != nil {
		t.Fatalf("image: %v", err)
	}
	if img.Kind != "image" || img.MIMEType != "image/png" || !img.IsBinary() || !strings.Contains(img.Chip(), "img: shot.png") {
		t.Fatalf("bad image attachment: %+v", img)
	}

	// PDF file.
	pdfPath := filepath.Join(dir, "doc.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pdf, err := FromPath(`"` + pdfPath + `"`) // quoted drag-and-drop path
	if err != nil {
		t.Fatalf("pdf: %v", err)
	}
	if pdf.Kind != "pdf" || pdf.MIMEType != "application/pdf" || !pdf.IsBinary() {
		t.Fatalf("bad pdf attachment: %+v", pdf)
	}

	// Unknown binary rejected.
	binPath := filepath.Join(dir, "app.exe")
	if err := os.WriteFile(binPath, []byte{'M', 'Z', 0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := FromPath(binPath); err == nil {
		t.Fatal("expected binary file to be rejected")
	}

	// Chips + text block formatting.
	chips := FormatChips([]Attachment{img, txt})
	if !strings.Contains(chips, "img: shot.png") || !strings.Contains(chips, "doc: spec.md") {
		t.Fatalf("chips = %q", chips)
	}
	blocks := FormatTextBlocks([]Attachment{img, txt})
	if !strings.Contains(blocks, "### Attached: spec.md") || strings.Contains(blocks, "shot.png") {
		t.Fatalf("blocks = %q", blocks)
	}
}

func TestExtractDOCXText(t *testing.T) {
	dir := t.TempDir()
	docxPath := filepath.Join(dir, "notes.docx")
	f, err := os.Create(docxPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<w:document><w:body><w:p><w:r><w:t>Hello DOCX</w:t></w:r></w:p><w:p><w:r><w:t>Second line</w:t></w:r></w:p></w:body></w:document>`))
	_ = zw.Close()
	_ = f.Close()

	att, err := FromPath(docxPath)
	if err != nil {
		t.Fatalf("docx: %v", err)
	}
	if att.Kind != "docx" || !strings.Contains(att.Text, "Hello DOCX") || !strings.Contains(att.Text, "Second line") {
		t.Fatalf("bad docx extract: %+v", att)
	}
}

func TestParseTaggedClipboardAndCleanup(t *testing.T) {
	dir := t.TempDir()
	txtPath := filepath.Join(dir, "copied.txt")
	if err := os.WriteFile(txtPath, []byte("copied body"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := parseTaggedClipboard("__COS_FILES__\n" + txtPath + "\n")
	if err != nil || len(res.Attachments) != 1 || res.Attachments[0].Name != "copied.txt" {
		t.Fatalf("parse files: res=%+v err=%v", res, err)
	}
	res2, err := parseTaggedClipboard("__COS_TEXT__\n" + txtPath + "\n")
	if err != nil || len(res2.Attachments) != 1 {
		t.Fatalf("parse text path: res=%+v err=%v", res2, err)
	}
	res3, err := parseTaggedClipboard("__COS_TEXT__\njust plain text")
	if err != nil || res3.Text != "just plain text" {
		t.Fatalf("parse plain text: res=%+v err=%v", res3, err)
	}

	oldFile := filepath.Join(dir, "old.png")
	_ = os.WriteFile(oldFile, []byte{1}, 0o600)
	oldTime := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(oldFile, oldTime, oldTime)
	CleanupOld(dir, 24*time.Hour)
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatal("expected old attachment to be cleaned up")
	}
}
