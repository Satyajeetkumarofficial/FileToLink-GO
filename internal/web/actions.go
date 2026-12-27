package web

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
)

// adminAction runs one button of the admin panel.
func (s *Server) adminAction(r *http.Request) string {
	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return "Invalid user ID"
	}
	ctx := r.Context()
	switch r.PostFormValue("action") {
	case "ban":
		if err := s.DB.BanUser(ctx, db.Ban{ID: id, Reason: "Banned from web panel", BannedAt: time.Now()}); err != nil {
			return "Ban failed"
		}
		return "User banned"
	case "unban":
		if !s.DB.UnbanUser(ctx, id) {
			return "User was not banned"
		}
		return "User unbanned"
	case "premium":
		if err := s.DB.ExtendPremium(ctx, id, 30); err != nil {
			return "Premium failed"
		}
		return "30 days Premium added"
	case "nopremium":
		if err := s.DB.SetPremium(ctx, id, time.Now()); err != nil {
			return "Failed"
		}
		return "Premium removed"
	}
	return "Unknown action"
}

type foundUser struct {
	db.User
	Premium, Banned bool
}

func (s *Server) found(ctx context.Context, q string) []foundUser {
	var out []foundUser
	for _, u := range s.DB.SearchUsers(ctx, q) {
		out = append(out, foundUser{u, s.DB.IsPremium(ctx, u.ID), s.DB.IsBanned(ctx, u.ID)})
	}
	return out
}
