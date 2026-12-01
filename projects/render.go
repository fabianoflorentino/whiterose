package projects

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
)

// WriteJSON writes the statuses as indented JSON.
func WriteJSON(w io.Writer, statuses []Status) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(statuses)
}

// PrintTable writes a human-readable status table.
func PrintTable(w io.Writer, statuses []Status) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PROJECT\tBRANCH\tDIRTY\tAHEAD\tBEHIND\tUPSTREAM\tSTATUS")

	for _, status := range statuses {
		state := "ok"
		if status.Error != "" {
			state = "ERROR: " + status.Error
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%s\t%s\n",
			status.Name, dash(status.Branch), status.Dirty, status.Ahead, status.Behind, dash(status.Upstream), state)
	}

	_ = tw.Flush()
}

func dash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}
