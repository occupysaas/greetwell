// Package contacts keeps the people who write to us and their companies.
package contacts

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Service answers the operations about contacts and companies.
type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
}

// What an operation needs.
const (
	see    = access.SeeContacts
	edit   = access.WriteContacts
	remove = access.DeleteContacts
)

// CanSee returns an error if u may not see the contact, or there is none.
func (s *Service) CanSee(ctx context.Context, u auth.User, id string) error {
	if err := u.Access.Need(see); err != nil {
		return err
	}
	var known bool
	if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM contacts WHERE id = $1)", id).Scan(&known); err != nil {
		return err
	}
	if !known {
		return errContact
	}
	return nil
}

type handler func(http.ResponseWriter, *http.Request, auth.User) error

// may is h for someone with the permission.
func (s *Service) may(p access.Permission, h handler) http.HandlerFunc {
	return s.Auth.Require(func(w http.ResponseWriter, r *http.Request, u auth.User) error {
		if err := u.Access.Need(p); err != nil {
			return err
		}
		return h(w, r, u)
	})
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /contacts", s.may(see, s.listContacts))
	mux.HandleFunc("POST /contacts", s.may(edit, s.createContact))
	mux.HandleFunc("POST /contacts/search", s.may(see, s.searchContacts))
	mux.HandleFunc("POST /contacts/merge", s.may(edit, s.mergeContact))
	mux.HandleFunc("GET /contacts/{contact_id}", s.may(see, s.showContact))
	mux.HandleFunc("PUT /contacts/{contact_id}", s.may(edit, s.updateContact))
	mux.HandleFunc("DELETE /contacts/{contact_id}", s.may(remove, s.deleteContact))
	mux.HandleFunc("GET /contacts/{contact_id}/{part}", s.may(see, s.contactPart))
	mux.HandleFunc("POST /contacts/{contact_id}/archive", s.may(edit, s.mark("archived", true)))
	mux.HandleFunc("POST /contacts/{contact_id}/unarchive", s.may(edit, s.mark("archived", false)))
	mux.HandleFunc("POST /contacts/{contact_id}/block", s.may(edit, s.mark("blocked", true)))
	mux.HandleFunc("POST /contacts/{contact_id}/companies", s.may(edit, s.attachCompany))
	mux.HandleFunc("DELETE /contacts/{contact_id}/companies/{company_id}", s.may(edit, s.detachCompany))
	mux.HandleFunc("POST /contacts/{contact_id}/notes", s.may(edit, s.createNote))
	mux.HandleFunc("GET /notes/{note_id}", s.may(see, s.showNote))
	mux.HandleFunc("POST /contacts/{contact_id}/tags", s.may(edit, s.attachTagToContact))
	mux.HandleFunc("DELETE /contacts/{contact_id}/tags/{tag_id}", s.may(edit, s.detachTagFromContact))

	mux.HandleFunc("POST /companies", s.may(edit, s.saveCompany))
	mux.HandleFunc("GET /companies", s.may(see, s.findCompany))
	mux.HandleFunc("POST /companies/list", s.may(see, s.listCompanies))
	mux.HandleFunc("GET /companies/scroll", s.may(see, s.scrollCompanies))
	mux.HandleFunc("GET /companies/{company_id}", s.may(see, s.showCompany))
	mux.HandleFunc("PUT /companies/{company_id}", s.may(edit, s.updateCompany))
	mux.HandleFunc("DELETE /companies/{company_id}", s.may(remove, s.deleteCompany))
	mux.HandleFunc("GET /companies/{company_id}/contacts", s.may(see, s.companyContacts))
	mux.HandleFunc("GET /companies/{company_id}/segments", s.may(see, s.listCompanySegments))

	mux.HandleFunc("GET /data_attributes", s.Auth.Require(s.listDataAttributes))
	mux.HandleFunc("POST /data_attributes", s.Auth.RequireAdministrator(s.createDataAttribute))
	mux.HandleFunc("PUT /data_attributes/{data_attribute_id}", s.Auth.RequireAdministrator(s.updateDataAttribute))

	mux.HandleFunc("GET /tags", s.Auth.Require(s.listTags))
	mux.HandleFunc("POST /tags", s.Auth.Require(s.createTag))
	mux.HandleFunc("GET /tags/{tag_id}", s.Auth.Require(s.findTag))
	mux.HandleFunc("DELETE /tags/{tag_id}", s.Auth.RequireAdministrator(s.deleteTag))

	mux.HandleFunc("GET /segments", s.may(see, s.listSegments))
	mux.HandleFunc("GET /segments/{segment_id}", s.may(see, s.retrieveSegment))

	mux.HandleFunc("GET "+auth.Path+"/contacts", s.may(see, s.appContacts))
	mux.HandleFunc("GET "+auth.Path+"/contacts/{id}", s.may(see, s.appContact))
	mux.HandleFunc("POST "+auth.Path+"/contacts/{id}/block", s.may(edit, s.block))
	mux.HandleFunc("DELETE "+auth.Path+"/contacts/{id}/block", s.may(edit, s.unblock))
	mux.HandleFunc("GET "+auth.Path+"/companies", s.may(see, s.appCompanies))
	mux.HandleFunc("GET "+auth.Path+"/contacts/{id}/deletion", s.may(remove, s.deletion))
	mux.HandleFunc("POST "+auth.Path+"/companies", s.may(edit, s.addCompany))
	mux.HandleFunc("GET "+auth.Path+"/tags", s.Auth.Require(s.appTags))
	mux.HandleFunc("GET "+auth.Path+"/segments", s.may(see, s.appSegments))
	mux.HandleFunc("POST "+auth.Path+"/segments", s.may(edit, s.saveSegment))
	mux.HandleFunc("PUT "+auth.Path+"/segments/{id}", s.may(edit, s.saveSegment))
	mux.HandleFunc("DELETE "+auth.Path+"/segments/{id}", s.may(edit, s.deleteSegment))
}

// contactPart shares one route, because http.ServeMux can't tell
// /contacts/find_by_external_id/{external_id} from /contacts/{contact_id}/notes.
func (s *Service) contactPart(w http.ResponseWriter, r *http.Request, u auth.User) error {
	part := r.PathValue("part")
	switch {
	case r.PathValue("contact_id") == "find_by_external_id":
		return s.showByExternalID(w, r, part)
	case part == "companies":
		return s.contactCompanies(w, r)
	case part == "notes":
		return s.listNotes(w, r)
	case part == "tags":
		return s.listContactTags(w, r)
	case part == "segments":
		return s.listContactSegments(w, r)
	}
	return httpapi.Fail(http.StatusNotFound, "There is nothing at this address.")
}

var (
	errContact = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such contact."}
	errCompany = &httpapi.Error{Status: http.StatusNotFound, Code: "company_not_found", Message: "There is no such company."}
)
