package agent

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
)

type systemState struct {
	Version string `json:"version"`
	// Channel is stable, nightly, prerelease or development, Deployment binary
	// or docker.
	Channel    string `json:"channel"`
	Deployment string `json:"deployment"`
	Started    string `json:"started_at"`
	Memory     uint64 `json:"memory_bytes"`
	Database   int64  `json:"database_bytes"`
	// Latest is the version there is, CheckError why that is not known.
	Latest     string `json:"latest_version,omitempty"`
	Available  bool   `json:"update_available"`
	CheckError string `json:"update_check_error,omitempty"`
	CanInstall bool   `json:"can_install"`
	// Installing is a version on its way, InstallError why the last one came to
	// nothing.
	Installing   string `json:"installing,omitempty"`
	InstallError string `json:"install_error,omitempty"`
}

// word is what the API calls something, less what all of its kind begin with.
func word(value fmt.Stringer, start string) string {
	return strings.ToLower(strings.TrimPrefix(value.String(), start))
}

func (t *tools) getSystem(ctx context.Context, _ auth.MCPKey, _ struct{}) (systemState, error) {
	info, err := t.system.GetSystemInfo(ctx, &v1.GetSystemInfoRequest{})
	if err != nil {
		return systemState{}, err
	}
	out := systemState{
		Version: info.Version, Channel: word(info.Channel, "RELEASE_CHANNEL_"), Deployment: word(info.Deployment, "DEPLOYMENT_"),
		Started: moment(time.Now().Unix() - info.UptimeSeconds), Memory: info.MemoryBytes, Database: info.DbBytes,
		CanInstall: info.CanInstall, Installing: info.Installing, InstallError: info.InstallError,
	}
	if found, err := t.system.CheckUpdate(ctx, &v1.CheckUpdateRequest{}); err != nil {
		out.CheckError = said(err)
	} else {
		out.Latest, out.Available = found.Version, found.Available
	}
	return out, nil
}

type installArg struct {
	Version string `json:"version" jsonschema:"要安装的版本，即 mio_get_system 返回的 latest_version"`
}

type installing struct {
	Version string `json:"installing"`
}

func (t *tools) installUpdate(ctx context.Context, _ auth.MCPKey, in installArg) (installing, error) {
	version := strings.TrimPrefix(in.Version, "v")
	_, err := t.system.InstallUpdate(ctx, &v1.InstallUpdateRequest{Version: version})
	return installing{version}, err
}

type logsArg struct {
	Level  string `json:"level,omitempty" jsonschema:"仅返回该级别及以上的日志，例如 warn 返回警告和错误"`
	Search string `json:"search,omitempty" jsonschema:"仅返回包含该文本的日志，不区分大小写"`
	Limit  int    `json:"limit,omitempty" jsonschema:"返回的最大条数，默认 100，上限 1000，优先返回最新的"`
}

// logLevels are in the order of how much they matter, as the API has them.
var logLevels = []any{"debug", "info", "warn", "error"}

type logsHead struct {
	// Level is the lowest one that is recorded.
	Level   string `json:"recorded_level"`
	Matches int    `json:"matches"`
	Shown   int    `json:"shown"`
}

func (t *tools) listLogs(ctx context.Context, _ auth.MCPKey, in logsArg) ([]string, error) {
	limit, err := limited(in.Limit, 100, 1000)
	if err != nil {
		return nil, err
	}
	reply, err := t.system.ListLogs(ctx, &v1.ListLogsRequest{})
	if err != nil {
		return nil, err
	}
	least := v1.LogLevel(slices.Index(logLevels, any(in.Level)) + 1)
	query := strings.ToLower(strings.TrimSpace(in.Search))
	var lines []string
	for _, e := range reply.Entries {
		if line := logLine(e); e.Level >= least && strings.Contains(strings.ToLower(line), query) {
			lines = append(lines, line)
		}
	}
	latest := lines[max(len(lines)-limit, 0):]
	head := logsHead{word(reply.Level, "LOG_LEVEL_"), len(lines), len(latest)}
	return []string{plain(head), strings.Join(latest, "\n")}, nil
}

// logLine writes a record of the log the way logs are written.
func logLine(e *v1.LogEntry) string {
	var b strings.Builder
	b.WriteString(time.UnixMilli(e.Time).Format(time.RFC3339) + " " + word(e.Level, "LOG_LEVEL_") + " " + e.Msg)
	for _, f := range e.Attrs {
		value := f.Value
		if value == "" || strings.ContainsAny(value, " \t\n\"=") {
			value = strconv.Quote(value)
		}
		b.WriteString(" " + f.Key + "=" + value)
	}
	return b.String()
}
