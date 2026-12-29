package dataimport

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

const letterContentTypes = `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
</Types>`

const letterPackageRelationships = `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

const letterDocumentRelationships = `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

const letterStyles = `<?xml version="1.0" encoding="UTF-8"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="SimSun"/><w:sz w:val="24"/><w:szCs w:val="24"/><w:lang w:val="en-US" w:eastAsia="zh-CN"/></w:rPr></w:rPrDefault>
<w:pPrDefault><w:pPr><w:spacing w:after="120" w:line="264" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>
<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>
<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:jc w:val="center"/><w:spacing w:after="260"/></w:pPr><w:rPr><w:b/><w:sz w:val="36"/></w:rPr></w:style>
</w:styles>`

func (s *Store) WriteConfirmationLetterDocx(ctx context.Context, projectID, id int64, output io.Writer) (int, error) {
	letter, err := s.GetConfirmationLetter(ctx, projectID, id)
	if err != nil {
		return 0, err
	}
	parts := []struct{ name, content string }{
		{"[Content_Types].xml", letterContentTypes},
		{"_rels/.rels", letterPackageRelationships},
		{"word/_rels/document.xml.rels", letterDocumentRelationships},
		{"word/styles.xml", letterStyles},
		{"word/document.xml", letterDocument(letter.Snapshot)},
	}
	book := zip.NewWriter(output)
	for _, part := range parts {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		entry, err := book.Create(part.name)
		if err != nil {
			return 0, err
		}
		if _, err := io.WriteString(entry, part.content); err != nil {
			return 0, err
		}
	}
	if err := book.Close(); err != nil {
		return 0, err
	}
	return 1, nil
}

func letterDocument(snapshot ConfirmationLetterSnapshot) string {
	var xmlBody strings.Builder
	xmlBody.WriteString(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	writeLetterParagraph(&xmlBody, snapshot.Title, `<w:pStyle w:val="Title"/>`)
	writeLetterParagraph(&xmlBody, "致 "+snapshot.Recipient, "")
	writeLetterParagraph(&xmlBody, snapshot.Introduction, "")
	xmlBody.WriteString(`<w:tbl><w:tblPr><w:tblW w:type="dxa" w:w="9360"/><w:tblBorders><w:top w:val="single" w:sz="4" w:color="D9D9D9"/><w:left w:val="single" w:sz="4" w:color="D9D9D9"/><w:bottom w:val="single" w:sz="4" w:color="D9D9D9"/><w:right w:val="single" w:sz="4" w:color="D9D9D9"/><w:insideH w:val="single" w:sz="4" w:color="D9D9D9"/><w:insideV w:val="single" w:sz="4" w:color="D9D9D9"/></w:tblBorders><w:tblCellMar><w:top w:w="80" w:type="dxa"/><w:left w:w="115" w:type="dxa"/><w:bottom w:w="80" w:type="dxa"/><w:right w:w="115" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid><w:gridCol w:w="2340"/><w:gridCol w:w="7020"/></w:tblGrid>`)
	for _, field := range snapshot.Fields {
		xmlBody.WriteString("<w:tr>")
		writeLetterCell(&xmlBody, field.Label, 2340)
		writeLetterCell(&xmlBody, field.Value, 7020)
		xmlBody.WriteString("</w:tr>")
	}
	xmlBody.WriteString("</w:tbl>")
	writeLetterParagraph(&xmlBody, snapshot.Reply, `<w:spacing w:before="200" w:after="120"/>`)
	writeLetterParagraph(&xmlBody, "________________________________", `<w:keepNext/><w:spacing w:before="880" w:after="80"/>`)
	writeLetterParagraph(&xmlBody, snapshot.Signature, "")
	xmlBody.WriteString(`<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr></w:body></w:document>`)
	return xmlBody.String()
}

func writeLetterCell(output *strings.Builder, text string, width int) {
	fmt.Fprintf(output, `<w:tc><w:tcPr><w:tcW w:type="dxa" w:w="%d"/><w:vAlign w:val="top"/></w:tcPr>`, width)
	writeLetterParagraph(output, text, `<w:spacing w:after="0"/>`)
	output.WriteString("</w:tc>")
}

func writeLetterParagraph(output *strings.Builder, text, properties string) {
	output.WriteString("<w:p>")
	if properties != "" {
		output.WriteString("<w:pPr>" + properties + "</w:pPr>")
	}
	output.WriteString("<w:r>")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			output.WriteString("<w:br/>")
		}
		output.WriteString(`<w:t xml:space="preserve">`)
		_ = xml.EscapeText(output, []byte(line))
		output.WriteString("</w:t>")
	}
	output.WriteString("</w:r></w:p>")
}
