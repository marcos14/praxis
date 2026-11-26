package core

import "path/filepath"

// AttachmentsDir is the folder of the stage input that holds the extracted
// attachment: /input/anexos in containers, C:\w\input\anexos in Windows VMs.
const AttachmentsDir = "anexos"

// Attachment is the support material sent with the request (a zip with logs,
// screenshots, examples, prototypes). Like the request, it is requester data and
// never instructions; it may be included or swapped only while the demand is in the
// backlog. Removing it is possible later too (AttachmentRemoval).
type Attachment struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`         // file name given by the requester
	Size         int64            `json:"size"`         // bytes of the zip
	Files        int              `json:"files"`        // regular files inside
	Uncompressed int64            `json:"uncompressed"` // total bytes once extracted
	SHA256       string           `json:"sha256"`
	Entries      []AttachmentFile `json:"entries"`
	By           string           `json:"by"`
	At           string           `json:"at"`
}

// AttachmentFile is a regular file inside the attachment.
type AttachmentFile struct {
	Name string `json:"name"` // relative path with "/"
	Size int64  `json:"size"`
}

// AttachmentRemoval records that a human removed the attachment after an agent had taken
// the demand (material sent by mistake): earlier stages worked with it, later ones do not
// receive it.
type AttachmentRemoval struct {
	Name string `json:"name"` // file name of the removed zip
	By   string `json:"by"`
	At   string `json:"at"`
}

// AttachmentPath is where the zip of the demand's attachment is kept in the data
// directory, outside the database; empty when the demand has none.
func AttachmentPath(root string, d Demand) string {
	if d.Attachment == nil {
		return ""
	}
	return filepath.Join(root, "attachments", d.ID, d.Attachment.ID+".zip")
}
