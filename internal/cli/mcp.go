package cli

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/rojcarranza/cali/internal/install"
)

// searchIn is the input of the search_skills tool.
type searchIn struct {
	Query string `json:"query,omitempty" jsonschema:"words describing the use case; empty lists every skill"`
}

type searchOut struct {
	Skills []catalogRow `json:"skills"`
}

type loadIn struct {
	Names []string `json:"names" jsonschema:"names of manifest skills to load, as search_skills returns them"`
}

type loadedFolder struct {
	Name   string `json:"name"`
	Target string `json:"target"`
	Result string `json:"result"` // loaded, already loaded or kept
	Path   string `json:"path,omitempty"`
	// SkillMD is the file to read; its other files sit beside it.
	SkillMD string `json:"skill_md,omitempty"`
}

type loadOut struct {
	Folders []loadedFolder `json:"folders"`
}

// searchRows keeps the rows that match a word of query in their name or
// description, best match first. An empty query keeps every row.
func searchRows(rows []catalogRow, query string) []catalogRow {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return rows
	}
	type hit struct {
		row   catalogRow
		score int
	}
	var hits []hit
	for _, r := range rows {
		text := strings.ToLower(r.Name + " " + r.Description)
		score := 0
		for _, w := range words {
			if strings.Contains(text, w) {
				score++
			}
		}
		if score > 0 {
			hits = append(hits, hit{r, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	out := []catalogRow{}
	for _, h := range hits {
		out = append(out, h.row)
	}
	return out
}

// newMCPServer serves the catalog and loading (ADR 0012) over the same code
// as cali catalog and cali load. d.Stdout must not be the protocol stream.
func newMCPServer(d install.Deps, global bool) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "cali", Version: version}, nil)
	mcp.AddTool(s, &mcp.Tool{
		Name: "search_skills",
		Description: "Search the skills in cali.yaml by use case. Returns each match's name, description, " +
			"whether it loads on demand, whether it is loaded now and which skills it requires. " +
			"Then call load_skill for the ones that fit.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, searchOut, error) {
		st, err := loadFrom(d, global)
		if err != nil {
			return nil, searchOut{}, err
		}
		rows, err := catalogRows(st, d.Dirs.Data, io.Discard)
		if err != nil {
			return nil, searchOut{}, err
		}
		return nil, searchOut{searchRows(rows, in.Query)}, nil
	})
	mcp.AddTool(s, &mcp.Tool{
		Name: "load_skill",
		Description: "Copy skills into the skills folders and return their paths. " +
			"Read each skill_md file, and the files beside it, to use the skill. " +
			"A folder you edited is kept and reported as kept.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in loadIn) (*mcp.CallToolResult, loadOut, error) {
		if len(in.Names) == 0 {
			return nil, loadOut{}, errors.New("names is empty")
		}
		rep, err := install.Load(ctx, d, in.Names)
		if err != nil && !errors.Is(err, install.ErrSkipped) {
			return nil, loadOut{}, err
		}
		out := loadOut{Folders: []loadedFolder{}}
		for _, a := range rep.Actions {
			f := loadedFolder{Name: a.Name, Target: a.Target, Result: a.Kind}
			if a.Kind != "kept" {
				f.Path, f.SkillMD = a.Detail, filepath.Join(a.Detail, "SKILL.md")
			}
			out.Folders = append(out.Folders, f)
		}
		return nil, out, nil
	})
	return s
}

func newMCPCmd(global *bool) *cobra.Command {
	var only []string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve the skill catalog and loading to an agent over MCP (stdio)",
		Long: "Run an MCP server on stdin and stdout with two tools: search_skills and load_skill. " +
			"They use the same catalog and load code as cali catalog and cali load. " +
			"Point your agent app at the command 'cali mcp' (add -g for your global skills). " +
			"Where MCP is blocked, the /cali skill does the same through the CLI.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validTargets(only); err != nil {
				return err
			}
			d, err := deps(io.Discard) // stdout carries the protocol
			if err != nil {
				return err
			}
			d.Targets = only
			d.Global = *global
			return newMCPServer(d, *global).Run(cmd.Context(), &mcp.StdioTransport{})
		},
	}
	targetFlag(cmd, &only)
	return cmd
}
