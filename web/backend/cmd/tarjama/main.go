package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"tarjama/web/internal/studio"
	"time"
)

func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	command := "api"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	if command == "healthcheck" {
		client := http.Client{Timeout: 3 * time.Second}
		r, e := client.Get("http://127.0.0.1:8090/readyz")
		if e != nil {
			return fmt.Errorf("not ready")
		}
		defer r.Body.Close()
		if r.StatusCode != 204 {
			return fmt.Errorf("not ready")
		}
		return nil
	}
	if command == "fresh-pipeline-qualification" {
		return studio.FreshPipelineQualificationCommand(ctx, os.Args[2:])
	}
	if command == "media" {
		return studio.RunMedia(ctx)
	}
	if command == "egress" {
		return studio.RunEgress(ctx)
	}
	if command == "sandbox-check" {
		return studio.CheckMediaSandbox(ctx)
	}
	if command == "isolated-tool" {
		return studio.RunIsolatedTool(ctx, os.Args[2:])
	}
	if command == "migrate" || command == "identity-link" {
		dsn, e := studio.LoadDatabaseURL()
		if e != nil {
			return e
		}
		migration, cancel := context.WithTimeout(ctx, 240*time.Second)
		defer cancel()
		startup, ready := context.WithTimeout(migration, 90*time.Second)
		s, e := studio.OpenWhenReady(startup, dsn)
		ready()
		if e != nil {
			return e
		}
		defer s.DB.Close()
		if command == "identity-link" {
			return studio.IdentityLinkCommand(migration, s, os.Args[2:])
		}
		return s.Migrate(migration)
	}
	loadConfig := studio.LoadConfig
	if command == "worker" || command == "dubbing-worker" {
		loadConfig = studio.LoadWorkerConfig
	}
	c, e := loadConfig()
	if e != nil {
		return e
	}
	s, e := studio.Open(ctx, c.DB)
	if e != nil {
		return fmt.Errorf("Base indisponible")
	}
	defer s.DB.Close()
	switch command {
	case "worker":
		return studio.RunWorker(ctx, s, c)
	case "dubbing-recovery-qualification":
		return studio.DubbingRecoveryQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-memory-recovery-qualification":
		return studio.DubbingMemoryRecoveryQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-memory-repin-qualification":
		return studio.DubbingMemoryRepinQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-exit1-recovery-qualification":
		return studio.DubbingExit1PrivateRecoveryQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-exit1-repin-qualification":
		return studio.DubbingExit1PrivateRepinQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-second-recovery-qualification":
		return studio.DubbingSecondPrivateRecoveryQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-second-repin-qualification":
		return studio.DubbingSecondPrivateRepinQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-private-assembly-recovery-qualification":
		return studio.DubbingPrivateAssemblyRecoveryQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-assembly-window-recovery-qualification":
		return studio.DubbingAssemblyWindowRecoveryQualificationCommand(ctx, s, os.Args[2:])
	case "dubbing-worker":
		dubbing, err := studio.LoadDubbingRuntimeCandidate()
		if err != nil {
			return err
		}
		if len(os.Args) == 3 && os.Args[2] == "--qualification-one-unit" {
			if c.Mode != "test" {
				return fmt.Errorf("Mode de qualification requis")
			}
			var database, schema string
			if err = s.DB.QueryRow(ctx, "SELECT current_database(),current_schema()").Scan(&database, &schema); err != nil || !validQualificationDatabase(c.Mode, database, schema) {
				return fmt.Errorf("Base de qualification requise")
			}
			worker, err := studio.NewDubbingWorkerCandidate(s, dubbing)
			if err != nil {
				return err
			}
			worked, err := worker.Once(ctx)
			if worker.Broker != nil && worker.Broker.HTTP != nil {
				worker.Broker.HTTP.CloseIdleConnections()
			}
			if err != nil {
				return err
			}
			if !worked {
				return fmt.Errorf("Aucune unité de qualification disponible")
			}
			log.Print("Une unité privée de doublage terminée")
			return nil
		}
		if len(os.Args) != 2 {
			return fmt.Errorf("Arguments du worker invalides")
		}
		return studio.RunDubbingWorkerRefreshing(ctx, func() (*studio.DubbingWorker, error) {
			return studio.NewDubbingWorkerCandidate(s, dubbing)
		})
	case "import":
		return studio.ImportCommand(ctx, s, c, os.Args[2:])
	case "gc":
		return studio.GarbageCollect(ctx, s, c)
	case "api":
		if e = os.MkdirAll(c.Storage, 0700); e != nil {
			return e
		}
		auth, e := studio.NewAuth(ctx, s, c)
		if e != nil {
			return e
		}
		server := studio.HTTPServer(c.Addr, (&studio.API{Store: s, Config: c, Auth: auth}).Routes())
		go func() {
			<-ctx.Done()
			end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			server.Shutdown(end)
		}()
		log.Print("Tarjama API prête")
		return server.ListenAndServe()
	default:
		return fmt.Errorf("Commande inconnue")
	}
}

func validQualificationDatabase(mode, database, schema string) bool {
	return mode == "test" && database == "qualification" && regexp.MustCompile(`^test_[0-9a-f]{32}$`).MatchString(schema)
}
