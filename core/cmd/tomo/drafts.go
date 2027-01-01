package main

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"tomo.dev/core/internal/drafts"
	"tomo.dev/core/internal/model"
)

func cmdCopies(base, sub string, args []string) error {
	if os.Getenv("TOMO_GRANT") != "" {
		return errors.New("only the user may manage coding copies")
	}
	fs := flag.NewFlagSet(sub, flag.ContinueOnError)
	patch := fs.Bool("patch", false, "print a Git patch, including untracked files")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("specify a room ID")
	}
	path := base + "/api/rooms/" + url.PathEscape(fs.Arg(0)) + "/" + sub
	if sub == "copies" {
		if fs.NArg() != 2 || (fs.Arg(1) != "on" && fs.Arg(1) != "off") {
			return errors.New("use copies <room_id> on|off")
		}
		var res struct{ Room model.Room }
		if err := doJSON(http.MethodPatch, path, map[string]bool{"enabled": fs.Arg(1) == "on"}, &res); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(res.Room)
		}
		fmt.Println(res.Room.ID, fs.Arg(1), res.Room.CopyGrant)
		return nil
	}
	if fs.NArg() != 1 {
		return errors.New("use changes <child_room_id> [--patch] [--json]")
	}
	if *patch {
		path += "?patch=true"
	}
	var review drafts.Review
	if err := doJSON(http.MethodGet, path, nil, &review); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(review)
	}
	if *patch {
		_, err := fmt.Fprint(os.Stdout, review.Patch)
		return err
	}
	fmt.Printf("%s\nBase: %s\n", review.Directory, review.Base)
	for _, f := range review.Files {
		if f.Binary {
			fmt.Printf("binary\t%q\n", f.Path)
		} else {
			fmt.Printf("+%d -%d\t%q\n", f.Added, f.Removed, f.Path)
		}
	}
	return nil
}
