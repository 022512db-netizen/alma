package api

// The structured presentation model (workspaceApiClient.getPresentationModel):
// the slides' editable elements, in inches, for the pptx preview's layers
// list and design mode.

import (
	"context"
	"net/http"
	"time"
)

// C1PresentationChartPoint is a chart data point's target.
type C1PresentationChartPoint struct {
	ChartElementID string  `json:"chartElementId"`
	SeriesIndex    int     `json:"seriesIndex"`
	PointIndex     int     `json:"pointIndex"`
	SeriesName     string  `json:"seriesName"`
	Category       string  `json:"category"`
	Value          float64 `json:"value"`
	SeriesColor    *string `json:"seriesColor,omitempty"`
	PointColor     *string `json:"pointColor,omitempty"`
}

// C1PresentationElement is PresentationElementModel.
type C1PresentationElement struct {
	ID              string                    `json:"id"`
	Type            string                    `json:"type"`
	Label           string                    `json:"label"`
	X               float64                   `json:"x"`
	Y               float64                   `json:"y"`
	W               float64                   `json:"w"`
	H               float64                   `json:"h"`
	ZIndex          float64                   `json:"zIndex"`
	ParentElementID string                    `json:"parentElementId,omitempty"`
	ChartPoint      *C1PresentationChartPoint `json:"chartPoint,omitempty"`
}

// C1PresentationSlide is one slide of the model.
type C1PresentationSlide struct {
	ID       string                  `json:"id"`
	Index    int                     `json:"index"`
	Elements []C1PresentationElement `json:"elements"`
}

// C1PresentationModel is PresentationModel.
type C1PresentationModel struct {
	ID        string                `json:"id"`
	Revision  float64               `json:"revision"`
	Title     string                `json:"title"`
	Layout    string                `json:"layout"` // "wide" | "standard"
	StatePath string                `json:"statePath"`
	Slides    []C1PresentationSlide `json:"slides"`
}

// C1PresentationModel is POST /api/presentations/model: nil when the
// deck has no structured state.
func (c *Client) C1PresentationModel(ctx context.Context, workspaceID, filePath string, external bool, presentationID string) (*C1PresentationModel, error) {
	body := map[string]any{"workspaceId": workspaceID, "filePath": filePath, "isExternal": external}
	if presentationID != "" {
		body["presentationId"] = presentationID
	}
	var out struct {
		Presentation *C1PresentationModel `json:"presentation"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/presentations/model", body, &out); err != nil {
		return nil, err
	}
	return out.Presentation, nil
}

// C1PresentationPreview is POST /api/presentations/preview with the
// checkpoint's slide: slideIndex >= 0 renders only that page (ImagePaths
// then holds it alone), and session supersedes this preview's older
// renders on the server.
func (c *Client) C1PresentationPreview(ctx context.Context, workspaceID, filePath string, external bool, slideIndex int, session string) (*ApPresentationPreview, error) {
	var out ApPresentationPreview
	body := map[string]any{"filePath": filePath, "isExternal": external}
	if workspaceID != "" {
		body["workspaceId"] = workspaceID
	}
	if slideIndex >= 0 {
		body["slideIndex"] = slideIndex
	}
	if session != "" {
		body["previewSessionId"] = session
	}
	hc := *c.HTTP
	hc.Timeout = 160 * time.Second
	slow := &Client{Base: c.Base, HTTP: &hc}
	if err := slow.do(ctx, http.MethodPost, "/api/presentations/preview", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
