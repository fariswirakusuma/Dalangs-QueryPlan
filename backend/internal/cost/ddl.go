package cost

import (
	"fmt"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

func IndexDDL(t catalog.Table, idx catalog.Index) string {
	return fmt.Sprintf("CREATE INDEX %s ON %s (%s);", idx.Name, t.Name, strings.Join(idx.Columns, ", "))
}
