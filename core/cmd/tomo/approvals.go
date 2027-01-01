package main

import (
	"errors"
	"flag"
	"fmt"
	"regexp"
)

var approvalID = regexp.MustCompile(`^approval_[0-9a-f]{12}$`)

func cmdApproval(base, sub string, args []string) error {
	fs := flag.NewFlagSet(sub, flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if sub == "approvals" {
		if fs.NArg() != 0 {
			return errors.New("usage: tomo approvals [--json]")
		}
		var data struct {
			Approvals []struct {
				ID        string `json:"id"`
				RoomID    string `json:"room_id"`
				RunID     string `json:"run_id"`
				Alias     string `json:"alias"`
				Title     string `json:"title"`
				Directory string `json:"directory"`
				Command   string `json:"command"`
				View      string `json:"view"`
				CreatedAt string `json:"created_at"`
			} `json:"approvals"`
		}
		if err := doJSON("GET", base+"/api/approvals", nil, &data); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(data.Approvals)
		}
		for _, a := range data.Approvals {
			fmt.Printf("%s  %s  %s  %q · %q\n  directory %q\n  /bin/sh -c %q\n", a.ID, a.RoomID, a.RunID, a.Alias, a.Title, a.Directory, a.Command)
		}
		return nil
	}
	if fs.NArg() != 1 || !approvalID.MatchString(fs.Arg(0)) {
		return errors.New("provide an approval ID from tomo approvals")
	}
	var out struct {
		Resolved bool `json:"resolved"`
	}
	if err := doJSON("POST", base+"/api/approvals/"+fs.Arg(0), map[string]bool{"allow": sub == "approve"}, &out); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out)
	}
	fmt.Println(fs.Arg(0), sub)
	return nil
}
