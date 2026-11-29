package server

import (
	"encoding/json"
	"net/http"
)

const publishStateKind = "resource_publish"

func (s *Server) publishedState(docID string) json.RawMessage {
	if d, err := s.DB.GetDoc(publishStateKind, docID); err == nil && len(d.Data) > 2 {
		return d.Data
	}
	return nil
}

func (s *Server) minePublish(w http.ResponseWriter, r *http.Request) (any, error) {
	return nil, remoteFeatureDisabled()
}
