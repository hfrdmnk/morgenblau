package actions

import (
	"context"
	"encoding/json/v2"
	"log/slog"

	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atprepo"
	"app/atsession"
	"app/lexicon"
	"app/pds"
	"app/standardfeed"
)

func deleteStandardSubscription(ctx context.Context, sess *atsession.Session, repo pds.Repo, publication, sidecarRkey string) error {
	const op = "unsubscribe: standard subscription"
	var writes []atprepo.RecordWrite
	existence, err := repo.ListRecords(ctx, sess, syntax.NSID(standardfeed.CollectionSubscription))
	if err != nil {
		slog.WarnContext(ctx, op+": list failed", "err", err)
		return upstream(upstreamPDSError)
	}
	for _, rec := range existence {
		if rec.Value["publication"] == publication {
			writes = append(writes, atprepo.RecordWrite{Collection: syntax.NSID(standardfeed.CollectionSubscription), Rkey: syntax.RecordKey(atprepo.RkeyFromATURI(rec.URI)), Delete: true})
		}
	}
	if sidecarRkey != "" {
		sidecars, err := repo.ListRecords(ctx, sess, syntax.NSID(lexicon.Subscription))
		if err != nil {
			slog.WarnContext(ctx, op+": sidecar list failed", "err", err)
			return upstream(upstreamPDSError)
		}
		for _, rec := range sidecars {
			if atprepo.RkeyFromATURI(rec.URI) == sidecarRkey {
				writes = append(writes, atprepo.RecordWrite{Collection: syntax.NSID(lexicon.Subscription), Rkey: syntax.RecordKey(sidecarRkey), Delete: true})
				break
			}
		}
	}
	if len(writes) == 0 {
		return nil
	}
	if _, err := repo.ApplyWrites(ctx, sess, writes); err != nil {
		slog.WarnContext(ctx, op+": delete failed", "err", err)
		return upstream(upstreamPDSError)
	}
	return nil
}

type sidecarWriteSpec struct {
	Existence           map[string]any
	ExistenceCollection syntax.NSID
	ExistenceRkey       syntax.RecordKey
	ExistenceOp         string

	Sidecar             map[string]any
	SidecarCollection   syntax.NSID
	ExistingSidecarRkey string
	SidecarCreateRkey   syntax.RecordKey
	SidecarOp           string
}

type sidecarWriteResult struct {
	ExistenceRef *atprepo.RecordRef
	SidecarRkey  string
}

func writeSidecarPair(ctx context.Context, sess *atsession.Session, repo pds.Repo, spec sidecarWriteSpec) (sidecarWriteResult, error) {
	var out sidecarWriteResult
	if spec.Existence != nil && spec.Sidecar != nil && spec.ExistingSidecarRkey == "" && (spec.ExistenceRkey == "" || spec.SidecarCreateRkey == "") {
		slog.WarnContext(ctx, spec.SidecarOp, "err", "atomic record creation requires client-chosen rkeys")
		return out, upstream(upstreamPDSError)
	}
	var writes []atprepo.RecordWrite
	if spec.Existence != nil && spec.ExistenceRkey != "" {
		writes = append(writes, atprepo.RecordWrite{Collection: spec.ExistenceCollection, Rkey: spec.ExistenceRkey, Record: spec.Existence})
	}
	if spec.Sidecar != nil && spec.ExistingSidecarRkey == "" && spec.SidecarCreateRkey != "" {
		writes = append(writes, atprepo.RecordWrite{Collection: spec.SidecarCollection, Rkey: spec.SidecarCreateRkey, Record: spec.Sidecar})
	}
	if len(writes) > 0 {
		refs, err := repo.ApplyWrites(ctx, sess, writes)
		if err != nil {
			confirmed, ok := confirmAtomicWrites(ctx, sess, repo, writes)
			if !ok {
				slog.WarnContext(ctx, spec.SidecarOp, "err", err)
				return out, upstream("could not confirm whether the PDS write committed")
			}
			refs = confirmed
		}
		refs = completeAtomicRefs(sess, writes, refs)
		for i, write := range writes {
			if spec.Existence != nil && write.Collection == spec.ExistenceCollection && write.Rkey == spec.ExistenceRkey {
				out.ExistenceRef = refs[i]
			}
			if spec.Sidecar != nil && write.Collection == spec.SidecarCollection && write.Rkey == spec.SidecarCreateRkey {
				out.SidecarRkey = write.Rkey.String()
			}
		}
		return out, nil
	}
	if spec.Existence != nil {
		ref, err := repo.CreateRecord(ctx, sess, spec.ExistenceCollection, spec.Existence)
		if err != nil {
			slog.WarnContext(ctx, spec.ExistenceOp, "err", err)
			return out, upstream(upstreamPDSError)
		}
		out.ExistenceRef = ref
	}
	if spec.Sidecar == nil {
		return out, nil
	}
	if spec.ExistingSidecarRkey == "" {
		ref, err := repo.CreateRecord(ctx, sess, spec.SidecarCollection, spec.Sidecar)
		if err != nil {
			slog.WarnContext(ctx, spec.SidecarOp, "err", err)
			return out, upstream(upstreamPDSError)
		}
		out.SidecarRkey = atprepo.RkeyFromATURI(ref.URI)
		return out, nil
	}
	if _, err := repo.PutRecord(ctx, sess, spec.SidecarCollection, spec.ExistingSidecarRkey, spec.Sidecar); err != nil {
		slog.WarnContext(ctx, spec.SidecarOp, "err", err)
		return out, upstream(upstreamPDSError)
	}
	out.SidecarRkey = spec.ExistingSidecarRkey
	return out, nil
}

func recordURI(sess *atsession.Session, write atprepo.RecordWrite) string {
	return "at://" + sess.Data.AccountDID.String() + "/" + write.Collection.String() + "/" + write.Rkey.String()
}

func completeAtomicRefs(sess *atsession.Session, writes []atprepo.RecordWrite, refs []*atprepo.RecordRef) []*atprepo.RecordRef {
	out := make([]*atprepo.RecordRef, len(writes))
	for i, write := range writes {
		uri := recordURI(sess, write)
		out[i] = &atprepo.RecordRef{URI: uri}
		if i < len(refs) && refs[i] != nil && refs[i].URI == uri {
			out[i].CID = refs[i].CID
		}
	}
	return out
}

func confirmAtomicWrites(ctx context.Context, sess *atsession.Session, repo pds.Repo, writes []atprepo.RecordWrite) ([]*atprepo.RecordRef, bool) {
	refs := make([]*atprepo.RecordRef, len(writes))
	for i, write := range writes {
		record, err := repo.GetRecord(ctx, sess, write.Collection, write.Rkey)
		if err != nil || record == nil || record.URI != recordURI(sess, write) || !sameRecordValue(record.Value, write.Record) {
			return nil, false
		}
		refs[i] = &atprepo.RecordRef{URI: record.URI, CID: record.CID}
	}
	return refs, true
}

func sameRecordValue(got, want map[string]any) bool {
	if _, expected := want["$type"]; !expected {
		normalized := make(map[string]any, len(got))
		for key, value := range got {
			if key != "$type" {
				normalized[key] = value
			}
		}
		got = normalized
	}
	gotJSON, err := json.Marshal(got, json.Deterministic(true))
	if err != nil {
		return false
	}
	wantJSON, err := json.Marshal(want, json.Deterministic(true))
	return err == nil && string(gotJSON) == string(wantJSON)
}
