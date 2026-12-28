package svg

type Theme struct {
	Background    string
	Wire          string
	WireLabel     string
	Text          string
	GateFill      string
	GateStroke    string
	MeasureFill   string
	MeasureStroke string
	SubFill       string
	SubStroke     string
	BarrierStroke string
}

func (t Theme) escaped() Theme {
	return Theme{
		Background:    escapeXML(t.Background),
		Wire:          escapeXML(t.Wire),
		WireLabel:     escapeXML(t.WireLabel),
		Text:          escapeXML(t.Text),
		GateFill:      escapeXML(t.GateFill),
		GateStroke:    escapeXML(t.GateStroke),
		MeasureFill:   escapeXML(t.MeasureFill),
		MeasureStroke: escapeXML(t.MeasureStroke),
		SubFill:       escapeXML(t.SubFill),
		SubStroke:     escapeXML(t.SubStroke),
		BarrierStroke: escapeXML(t.BarrierStroke),
	}
}

var Paper = Theme{
	Background:    "#ffffff",
	Wire:          "#000000",
	WireLabel:     "#000000",
	Text:          "#000000",
	GateFill:      "#ffffff",
	GateStroke:    "#000000",
	MeasureFill:   "#ffffff",
	MeasureStroke: "#000000",
	SubFill:       "#ffffff",
	SubStroke:     "#000000",
	BarrierStroke: "#000000",
}

var Cyber = Theme{
	Background:    "#0d1117",
	Wire:          "#4b5563",
	WireLabel:     "#4b5563",
	Text:          "#e5e7eb",
	GateFill:      "#1f2937",
	GateStroke:    "#0ea5e9",
	MeasureFill:   "#1f2937",
	MeasureStroke: "#10b981",
	SubFill:       "#1f2937",
	SubStroke:     "#8b5cf6",
	BarrierStroke: "#f59e0b",
}

func Switch(theme string) Theme {
	switch theme {
	case "paper":
		return Paper
	case "cyber":
		return Cyber
	default:
		return Paper
	}
}
