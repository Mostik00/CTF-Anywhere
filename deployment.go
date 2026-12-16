package main

import (
	"database/sql"
	"errors"
	"fmt"
)

func (a *app) mode() string {
	switch {
	case a.networkEpoch != nil:
		return "practice"
	case a.mediaDir != "":
		return "interactive"
	case len(a.labs) > 0:
		return "puzzles"
	default:
		return "static"
	}
}

// Bind before seeding challenges or sending worker leases. Each project has
// one event. A change of mode needs a separate project and fresh volumes.
func (a *app) bindDeployment() error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	want := a.mode()
	var saved string
	err = tx.QueryRow("SELECT mode FROM deployment WHERE id=1").Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) {
		// Older portals did not record the mode. Reject incompatible evidence
		// before recording the operator's choice on the first upgrade.
		var network, media, board bool
		if err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM device) OR EXISTS(SELECT 1 FROM enrollment)
			OR EXISTS(SELECT 1 FROM network_control), EXISTS(SELECT 1 FROM media),
			EXISTS(SELECT 1 FROM challenge WHERE id=-1)`).Scan(&network, &media, &board); err != nil {
			return err
		}
		if network && want != "practice" || media && a.mediaDir == "" || board && len(a.labs) == 0 {
			return errors.New("existing event needs its original deployment. Use a new project name to change modes")
		}
		if _, err = tx.Exec("INSERT INTO deployment VALUES(1,?)", want); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if saved != want {
		return fmt.Errorf("this event uses %s mode. Restore its original configuration or use a new project name for %s", saved, want)
	}
	return tx.Commit()
}
