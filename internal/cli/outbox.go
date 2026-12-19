package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
)

type outboxReplayOptions struct {
	dsn    string
	ids    string
	limit  int
	asJSON bool
}

func runOutbox(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "replay" {
		writeUsage(stderr)
		return ExitUsage
	}
	opts, code, ok := parseOutboxReplayFlags(args[1:], stderr)
	if !ok {
		return code
	}
	ids, err := parseReplayIDs(opts.ids)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "outbox replay: %v\n", err)
		return ExitUsage
	}
	if opts.limit <= 0 || opts.limit > outbox.MaxReplayLimit {
		_, _ = fmt.Fprintf(stderr, "outbox replay: --limit must be between 1 and %d\n", outbox.MaxReplayLimit)
		return ExitUsage
	}
	db, sqlDB, err := rpcboot.OpenMySQL(opts.dsn)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "outbox replay: database connection failed")
		return ExitError
	}
	defer func() { _ = sqlDB.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := outbox.ReplayDLQ(ctx, db, ids, opts.limit, time.Now())
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "outbox replay: replay failed")
		return ExitError
	}
	if err := writeReplayResult(stdout, res, opts.asJSON); err != nil {
		_, _ = fmt.Fprintf(stderr, "outbox replay: write result: %v\n", err)
		return ExitError
	}
	return ExitOK
}

func parseOutboxReplayFlags(args []string, stderr io.Writer) (outboxReplayOptions, int, bool) {
	var opts outboxReplayOptions
	fs := flag.NewFlagSet("outbox replay", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.dsn, "dsn", os.Getenv("FIM_DB_DSN"), "service MySQL DSN")
	fs.StringVar(&opts.ids, "ids", "", "comma-separated outbox row ids")
	fs.IntVar(&opts.limit, "limit", outbox.DefaultReplayLimit, "max rows to replay")
	fs.BoolVar(&opts.asJSON, "json", false, "print JSON result")
	if err := fs.Parse(args); err != nil {
		return opts, ExitUsage, false
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "outbox replay: unexpected argument %q\n", fs.Arg(0))
		return opts, ExitUsage, false
	}
	if strings.TrimSpace(opts.dsn) == "" {
		_, _ = fmt.Fprintln(stderr, "outbox replay: --dsn or FIM_DB_DSN is required")
		return opts, ExitUsage, false
	}
	return opts, ExitOK, true
}

func parseReplayIDs(raw string) ([]uint64, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(parts) == 0 {
		return nil, nil
	}
	seen := make(map[uint64]struct{}, len(parts))
	ids := make([]uint64, 0, len(parts))
	for _, part := range parts {
		id, err := strconv.ParseUint(part, 10, 64)
		if err != nil || id == 0 {
			return nil, fmt.Errorf("invalid id %q", part)
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) > outbox.MaxReplayLimit {
		return nil, fmt.Errorf("too many ids: max %d", outbox.MaxReplayLimit)
	}
	return ids, nil
}

func writeReplayResult(w io.Writer, res outbox.ReplayResult, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(res)
	}
	if len(res.IDs) == 0 {
		_, err := fmt.Fprintln(w, "replayed=0")
		return err
	}
	ids := make([]string, 0, len(res.IDs))
	for _, id := range res.IDs {
		ids = append(ids, strconv.FormatUint(id, 10))
	}
	_, err := fmt.Fprintf(w, "replayed=%d ids=%s\n", res.Replayed, strings.Join(ids, ","))
	return err
}
