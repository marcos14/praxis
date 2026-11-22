package core

import "path/filepath"

// Visual proposal: the analysis of an improvement that asked for one delivers the new or changed
// screens as images of the real application, in VisualDir of its output, with a manifest. The
// controller validates them (runner.visualScreens) and records the screens in the run and in the
// proposal; the files stay in the run's artifacts and are never copied into the database.
const (
	VisualDir      = "proposta-visual"    // output folder of the analysis; also the input folder of later stages
	VisualManifest = "telas.json"         // manifest inside VisualDir
	ReviewVisual   = "homologacao-visual" // output folder of the review with the final screens
	ReturnsDir     = "devolucoes"         // input folder of the analysis with the images of the returns
)

// Limits of a visual proposal and of the images of a return.
const (
	MaxScreens         = 5
	MaxScreenMarks     = 20
	MaxScreenImage     = 5 << 20  // bytes of one image of a screen
	MaxScreenImages    = 30 << 20 // bytes of all images of a proposal
	MaxReturnImages    = 6
	MaxReturnImage     = 5 << 20  // bytes of one image of a return
	MaxReturnImageSize = 20 << 20 // bytes of all images of a return
)

// Screen is one new or changed screen of a visual proposal. Before and After are paths relative to
// the output folder of the run that produced them ("proposta-visual/depois-1.png"); a new screen
// has no Before.
type Screen struct {
	Title       string `json:"title"`
	Description string `json:"description"` // what changes, in one sentence
	Before      string `json:"before,omitempty"`
	After       string `json:"after"`
	Marks       []Mark `json:"marks,omitempty"`
}

// Mark is a numbered note on a screen. N is the number of the impact it shows (1 is the first item
// of the proposal's impacts); X and Y, when present, are the position on the After image, in
// percent from its top left corner. Without them the mark is only text.
type Mark struct {
	N    int      `json:"n"`
	Text string   `json:"text"`
	X    *float64 `json:"x,omitempty"`
	Y    *float64 `json:"y,omitempty"`
}

// ReturnImage is an image a human sent with a returned proposal (a screenshot, usually pasted).
type ReturnImage struct {
	Name string `json:"name"` // stored file name: number, cleaned name and the extension of the real type
	Size int64  `json:"size"`
}

// ReturnImagesDir is where the images of the returns of a demand are kept, next to its
// attachment and outside the database: one folder per return ID.
func ReturnImagesDir(root, demandID string) string {
	return filepath.Join(root, "attachments", demandID, ReturnsDir)
}
