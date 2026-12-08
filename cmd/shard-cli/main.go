// Command shard-cli runs the engine from the terminal. It is the engine's
// test harness until the GUI exists.
//
//	shard-cli -o downloads file.torrent              download one torrent, then exit
//	shard-cli -state %APPDATA%\shard file.torrent    same, remembering it for next time
//	shard-cli -o downloads "magnet:?xt=urn:btih:..."   magnet link (metadata from peers)
//	shard-cli -state %APPDATA%\shard                 resume every saved torrent
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"time"

	"shard/engine/magnet"
	"shard/engine/metainfo"
	"shard/engine/session"
)

type options struct {
	out, state    string
	port          int
	seed, verbose bool
	dht           bool
	ratio         float64
	seedTime      time.Duration
	runFor        time.Duration
	extraTrackers []string
}

func main() {
	var o options
	flag.StringVar(&o.out, "o", ".", "download directory")
	flag.StringVar(&o.state, "state", "", "state directory for resume data; saved torrents are resumed")
	flag.IntVar(&o.port, "port", 6881, "TCP listen port for incoming peers")
	flag.BoolVar(&o.seed, "seed", false, "keep running after the download completes")
	flag.BoolVar(&o.verbose, "v", false, "debug logging")
	flag.BoolVar(&o.dht, "dht", true, "use the DHT to find peers (-dht=false to disable)")
	flag.Float64Var(&o.ratio, "ratio", 0, "stop seeding at this upload ratio (0 = unlimited)")
	flag.DurationVar(&o.seedTime, "seedtime", 0, "stop seeding after this long, e.g. 2h (0 = unlimited)")
	flag.DurationVar(&o.runFor, "for", 0, "exit cleanly after this long, e.g. 90s (0 = until Ctrl+C or done)")
	flag.Var((*trackerList)(&o.extraTrackers), "tracker", "extra tracker URL to announce to (repeatable)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: shard-cli [flags] [file.torrent | magnet-uri]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 1 || (flag.NArg() == 0 && o.state == "") {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(flag.Arg(0), o); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type trackerList []string

func (l *trackerList) String() string     { return strings.Join(*l, ",") }
func (l *trackerList) Set(s string) error { *l = append(*l, s); return nil }

func run(src string, o options) error {
	level := slog.LevelWarn
	if o.verbose {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if o.runFor > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.runFor)
		defer cancel()
	}

	c, err := session.NewClient(session.Config{
		ListenAddr:     fmt.Sprintf(":%d", o.port),
		StateDir:       o.state,
		DHT:            o.dht,
		SeedRatioLimit: o.ratio,
		SeedTimeLimit:  o.seedTime,
		Logger:         logger,
	})
	if err != nil {
		return err
	}
	defer func() {
		fmt.Println("\nstopping…")
		c.Close()
	}()

	if src == "" {
		return watchAll(ctx, c)
	}

	t, err := addSource(c, src, o.out)
	if err != nil {
		return err
	}
	t.AddTrackers(o.extraTrackers)
	if mi := t.MetaInfo(); mi != nil {
		fmt.Printf("%s\n  %s in %d files, %d pieces × %s, infohash %x\n",
			mi.Info.Name, human(mi.Info.TotalLength), len(mi.Info.Files), mi.Info.NumPieces(),
			human(mi.Info.PieceLength), mi.InfoHash)
	} else {
		ih := t.InfoHash()
		fmt.Printf("%s\n  magnet, infohash %x: fetching metadata from peers\n", t.Name(), ih)
	}
	metaShown := t.MetaInfo() != nil

	start := time.Now()
	done := t.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			done = nil
			s := t.Stats()
			fmt.Printf("\r%-110s\r", "")
			fmt.Printf("complete: %s (this run %s)\n", human(s.TotalLength), time.Since(start).Round(time.Second))
			if !o.seed {
				return nil
			}
			fmt.Println("seeding; Ctrl+C to stop")
		case <-tick.C:
			if mi := t.MetaInfo(); mi != nil && !metaShown {
				metaShown = true
				fmt.Printf("\r%-110s\r", "")
				fmt.Printf("metadata received: %s in %d files, %d pieces\n", human(mi.Info.TotalLength), len(mi.Info.Files), mi.Info.NumPieces())
			}
			fmt.Printf("\r%-110s", statusLine(t.Stats()))
		}
	}
}

// addSource adds a .torrent file or a magnet URI; one already in the state dir is resumed.
func addSource(c *session.Client, src, dir string) (*session.Torrent, error) {
	var ih [20]byte
	var t *session.Torrent
	var err error
	if strings.HasPrefix(strings.ToLower(src), "magnet:") {
		m, perr := magnet.Parse(src)
		if perr != nil {
			return nil, perr
		}
		ih = m.InfoHash
		t, err = c.AddMagnet(m, session.AddOptions{Dir: dir})
	} else {
		mi, lerr := metainfo.Load(src)
		if lerr != nil {
			return nil, lerr
		}
		ih = mi.InfoHash
		t, err = c.AddTorrent(mi, session.AddOptions{Dir: dir})
	}
	if errors.Is(err, session.ErrDuplicate) {
		t = c.Torrent(ih)
		t.Start()
		return t, nil
	}
	return t, err
}

// watchAll runs every saved torrent and prints one line per torrent every few seconds.
func watchAll(ctx context.Context, c *session.Client) error {
	ts := c.Torrents()
	if len(ts) == 0 {
		return errors.New("no saved torrents in the state directory")
	}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			fmt.Println(strings.Repeat("─", 60))
			for _, t := range c.Torrents() {
				s := t.Stats()
				fmt.Printf("%-40.40s %s\n", s.Name, statusLine(s))
			}
		}
	}
}

func statusLine(s session.Stats) string {
	pct := 0.0
	if s.TotalLength > 0 {
		pct = 100 * float64(s.BytesCompleted) / float64(s.TotalLength)
	}
	switch s.State {
	case session.StateMetadata:
		return fmt.Sprintf("fetching metadata  peers %d (known %d)", s.Peers, s.KnownPeers)
	case session.StateChecking:
		return fmt.Sprintf("checking %d/%d pieces", s.PiecesChecked, s.PiecesTotal)
	case session.StateError:
		return fmt.Sprintf("error: %v", s.Err)
	case session.StatePaused:
		if s.Finished {
			return fmt.Sprintf("finished (seed limit reached, ratio %.2f)", s.Ratio)
		}
		return fmt.Sprintf("paused %5.1f%%", pct)
	}
	eta := "-"
	if s.DownloadRate > 1024 && s.State == session.StateDownloading {
		eta = (time.Duration(float64(s.TotalLength-s.BytesCompleted)/s.DownloadRate) * time.Second).Round(time.Second).String()
	}
	line := fmt.Sprintf("%-11s %5.1f%%  ↓ %s/s  ↑ %s/s  peers %d (known %d)  ratio %.2f  ETA %s",
		s.State, pct, human(int64(s.DownloadRate)), human(int64(s.UploadRate)), s.Peers, s.KnownPeers, s.Ratio, eta)
	if s.HashFailures > 0 {
		line += fmt.Sprintf("  hashfail %d", s.HashFailures)
	}
	return line
}

func human(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
