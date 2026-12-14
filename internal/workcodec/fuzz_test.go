package workcodec

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	agentv1 "github.com/codename-dev/codename/internal/gen/agent/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// The decoders do not bound their input, so the harness does to keep every call fast.
const fuzzMaxInput = 1 << 17

// must builds static seed fixtures, so a failure is a bug in the fixture itself.
func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func fuzzWire(message proto.Message) []byte { return must(Canonical(message)) }

func fuzzFilled(size int, fill byte) []byte { return bytes.Repeat([]byte{fill}, size) }

func fuzzProof() *agentv1.ReportProof {
	return &agentv1.ReportProof{
		SessionId: envelopeFixtureID, AgentId: envelopeFixtureID, KeyId: "key-1", JournalCounter: 1, ReportSequence: 1,
		Signature: fuzzFilled(64, 1), SessionChallenge: fuzzFilled(32, 7),
	}
}

func fuzzTime() *timestamppb.Timestamp { return timestamppb.New(time.Unix(1_700_000_000, 0)) }

func fuzzWorkInput() *agentv1.WorkInput {
	return &agentv1.WorkInput{Action: &agentv1.WorkInput_ApplyRoute{ApplyRoute: &agentv1.ApplyRoute{
		Backends: []*agentv1.BackendEndpoint{{Uid: envelopeFixtureID, PrivateAddress: "10.2.0.4", Port: 8080}},
	}}}
}

func fuzzEnvelope() *agentv1.SignedEnvelope {
	envelope := digestFixture()
	envelope.ProtocolVersion, envelope.ResourceGeneration = 1, 1
	envelope.ExpiresAt, envelope.Signature = fuzzTime(), fuzzFilled(64, 1)
	input := must(InputDigest(envelope.Input))
	envelope.InputDigest = input[:]
	key := must(WorkDigest(envelope))
	envelope.WorkDigest = key[:]
	return envelope
}

func fuzzHello() *agentv1.HelloResult {
	return &agentv1.HelloResult{
		ProtocolVersion: 1, SessionId: envelopeFixtureID, AgentId: envelopeFixtureID, SessionChallenge: fuzzFilled(32, 7),
		LastReceiptSequence: 1, CheckpointProof: &agentv1.CheckpointProof{
			ClientNonce: fuzzFilled(32, 3), KeyId: "key-1", ExpiresAt: fuzzTime(), Signature: fuzzFilled(64, 1),
		},
	}
}

func fuzzReceipt() *agentv1.WorkReceipt {
	return &agentv1.WorkReceipt{
		OperationId: envelopeFixtureID, Step: 1, Sequence: 1, WorkDigest: fuzzFilled(32, 5), AgentId: envelopeFixtureID,
		TargetId: envelopeFixtureID, ReceiptPhase: agentv1.ReceiptPhase_RECEIPT_PHASE_REJECTED, ReportProof: fuzzProof(),
	}
}

func fuzzObservation() *agentv1.Observation {
	return &agentv1.Observation{Sequence: 1, ObservedAt: fuzzTime(), ReportProof: fuzzProof()}
}

func fuzzRenewal() *agentv1.CertificateRenewal {
	return &agentv1.CertificateRenewal{CsrDer: []byte("csr"), EnrollmentGeneration: 1, TrustGeneration: 1, ReportProof: fuzzProof()}
}

func fuzzJournal() *agentv1.JournalProof {
	return &agentv1.JournalProof{
		JournalInstance: envelopeFixtureID, JournalDigest: fuzzFilled(32, 4), PreviousJournalDigest: fuzzFilled(32, 6),
		SessionChallenge: fuzzFilled(32, 7), ReportProof: fuzzProof(),
	}
}

func fuzzRegressedJournal() *agentv1.JournalProof {
	previous := fuzzEnvelope()
	previous.Input = nil
	journal := fuzzJournal()
	journal.HistoryRegression = &agentv1.HistoryRegression{
		HelloSigningDigest: fuzzFilled(32, 8),
		CommittedEvidence:  &agentv1.HistoryRegression_PreviousEnvelope{PreviousEnvelope: previous},
	}
	return journal
}

func fuzzPoll() *agentv1.EnrollmentPoll {
	return &agentv1.EnrollmentPoll{EnrollmentId: envelopeFixtureID, Challenge: fuzzFilled(32, 9), Proof: fuzzFilled(64, 1)}
}

// fuzzCorpus adds, to each valid wire, a copy with trailing bytes and the shared hostile inputs.
func fuzzCorpus(valid ...[]byte) [][]byte {
	corpus := [][]byte{
		nil,
		{0x0a, 0xff, 0xff, 0xff, 0xff, 0x0f}, // field 1 claims a 4 GiB payload
		{0x08, 0x01, 0x08, 0x01},             // duplicated field
		{0xf8, 0x07, 0x01},                   // unknown field 127
	}
	for _, wire := range valid {
		corpus = append(corpus, wire, append(bytes.Clone(wire), 0))
	}
	return corpus
}

func fuzzNew(prototype proto.Message) proto.Message {
	return prototype.ProtoReflect().New().Interface()
}

// fuzzIsEmpty reports whether a failed decode left nothing behind.
func fuzzIsEmpty(result any) bool {
	if message, ok := result.(proto.Message); ok {
		return proto.Size(message) == 0
	}
	return reflect.ValueOf(result).IsZero()
}

type fuzzDecoder struct {
	decode    func([]byte) (any, error)
	prototype proto.Message // wire type the decoder reads; anything it accepts must also pass Decode
	same      func(a, b any) bool
}

func fuzzWrap[T any](decode func([]byte) (T, error), prototype proto.Message, same func(a, b T) bool) fuzzDecoder {
	if same == nil {
		same = func(a, b T) bool { return reflect.DeepEqual(a, b) }
	}
	return fuzzDecoder{
		decode:    func(data []byte) (any, error) { return decode(data) },
		prototype: prototype,
		same:      func(a, b any) bool { return same(a.(T), b.(T)) },
	}
}

func fuzzProtoSame[T proto.Message](a, b T) bool { return proto.Equal(a, b) }

// check decodes data twice and returns the result when it succeeds.
func (d fuzzDecoder) check(t *testing.T, data []byte) (any, bool) {
	t.Helper()
	got, err := d.decode(data)
	again, againErr := d.decode(data)
	if fmt.Sprint(err) != fmt.Sprint(againErr) || errors.Is(err, ErrNonCanonical) != errors.Is(againErr, ErrNonCanonical) {
		t.Fatalf("error differs between decodes: %v vs %v", err, againErr)
	}
	if err != nil {
		if !fuzzIsEmpty(got) {
			t.Fatalf("failed decode returned a partial result %#v: %v", got, err)
		}
		return nil, false
	}
	if !d.same(got, again) {
		t.Fatalf("decodes differ: %#v vs %#v", got, again)
	}
	if err := Decode(data, fuzzNew(d.prototype)); err != nil {
		t.Fatalf("decoder accepted bytes that Decode rejects: %v", err)
	}
	return got, true
}

func fuzzFuncs(f *testing.F, decoders []fuzzDecoder, corpus [][]byte, extra func(*testing.T, int, []byte, any)) {
	for _, wire := range corpus {
		f.Add(wire)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzMaxInput {
			return
		}
		for i, d := range decoders {
			if got, ok := d.check(t, data); ok && extra != nil {
				extra(t, i, data, got)
			}
		}
	})
}

func FuzzDecodeCanonical(f *testing.F) {
	valid := []proto.Message{
		fuzzWorkInput(), fuzzEnvelope(), fuzzHello(), fuzzReceipt(), fuzzObservation(), fuzzRegressedJournal(),
	}
	for kind, message := range valid {
		for _, wire := range fuzzCorpus(fuzzWire(message)) {
			f.Add(uint8(kind), wire)
		}
	}
	f.Fuzz(func(t *testing.T, kind uint8, data []byte) {
		if len(data) > fuzzMaxInput {
			return
		}
		prefilled := valid[int(kind)%len(valid)]
		dst := proto.Clone(prefilled)
		err := Decode(data, dst)
		if err != nil {
			if !errors.Is(err, ErrNonCanonical) {
				t.Fatalf("undocumented error: %v", err)
			}
			if !proto.Equal(dst, prefilled) {
				t.Fatalf("failed decode modified the destination: %v", err)
			}
			return
		}
		if canonical, err := Canonical(dst); err != nil || !bytes.Equal(canonical, data) {
			t.Fatalf("accepted bytes are not their own canonical form: %v", err)
		}
	})
}

func FuzzDecodeEnvelopeInput(f *testing.F) {
	decoder := fuzzWrap(DecodeEnvelopeInput, new(agentv1.WorkInput), fuzzProtoSame)
	fuzzFuncs(f, []fuzzDecoder{decoder}, fuzzCorpus(fuzzWire(fuzzWorkInput())), func(t *testing.T, _ int, data []byte, got any) {
		if canonical, err := Canonical(got.(*agentv1.WorkInput)); err != nil || !bytes.Equal(canonical, data) {
			t.Fatalf("decoded input does not re-encode to its wire bytes: %v", err)
		}
	})
}

func FuzzDecodeSignerInput(f *testing.F) {
	decoder := fuzzWrap(DecodeSignerInput, new(agentv1.WorkInput), func(a, b SignerInput) bool {
		return a.Action == b.Action && a.Digest == b.Digest && proto.Equal(a.message, b.message)
	})
	fuzzFuncs(f, []fuzzDecoder{decoder}, fuzzCorpus(fuzzWire(fuzzWorkInput())), func(t *testing.T, _ int, data []byte, got any) {
		input := got.(SignerInput)
		canonical, err := Canonical(input.message)
		digest, digestErr := InputDigest(input.message)
		if err != nil || !bytes.Equal(canonical, data) || digestErr != nil || digest != input.Digest {
			t.Fatalf("signer input lost its wire bytes or digest: %v %v", err, digestErr)
		}
	})
}

func FuzzDecodeSignedWork(f *testing.F) {
	decoder := fuzzWrap(DecodeSignedWork, new(agentv1.SignedEnvelope), nil)
	fuzzFuncs(f, []fuzzDecoder{decoder}, fuzzCorpus(fuzzWire(fuzzEnvelope())), func(t *testing.T, _ int, _ []byte, got any) {
		if input := got.(SignedWork).Evidence.Input; !bytes.HasPrefix(input, []byte(domain+"work-envelope/1\x00")) {
			t.Fatalf("signing input lacks its domain prefix: %q", input)
		}
	})
}

func FuzzDecodeSignerReports(f *testing.F) {
	decoders := []fuzzDecoder{
		fuzzWrap(DecodeRenewalProof, new(agentv1.CertificateRenewal), nil),
		fuzzWrap(DecodeWorkReceiptProof, new(agentv1.WorkReceipt), nil),
		fuzzWrap(DecodeJournalReport, new(agentv1.JournalProof), nil),
		fuzzWrap(DecodeHelloCheckpoint, new(agentv1.HelloResult), nil),
		fuzzWrap(DecodeEnrollmentPoll, new(agentv1.EnrollmentPoll), nil),
	}
	corpus := fuzzCorpus(
		fuzzWire(fuzzRenewal()), fuzzWire(fuzzReceipt()), fuzzWire(fuzzJournal()),
		fuzzWire(fuzzRegressedJournal()), fuzzWire(fuzzHello()), fuzzWire(fuzzPoll()),
	)
	fuzzFuncs(f, decoders, corpus, nil)
}

func checkCommitted(t *testing.T, decode func() (committedReport, error), preimage, signature []byte) {
	t.Helper()
	message, err := decode()
	again, againErr := decode()
	if fmt.Sprint(err) != fmt.Sprint(againErr) || (err == nil && !proto.Equal(message, again)) {
		t.Fatalf("decodes differ: %v vs %v", err, againErr)
	}
	if err != nil {
		if !errors.Is(err, ErrNonCanonical) || !fuzzIsEmpty(message) {
			t.Fatalf("rejection is not a clean ErrNonCanonical: %#v %v", message, err)
		}
		return
	}
	rebuilt, err := SigningInput(message)
	if err != nil || !bytes.Equal(rebuilt, preimage) || !bytes.Equal(message.GetReportProof().Signature, signature) {
		t.Fatalf("decoded report does not reproduce its signing input and signature: %v", err)
	}
}

func FuzzDecodeCommitted(f *testing.F) {
	receipt, observation := fuzzReceipt(), fuzzObservation()
	signature := receipt.ReportProof.Signature
	for _, message := range []proto.Message{receipt, observation} {
		preimage := must(SigningInput(message))
		f.Add(preimage, signature)
		f.Add(append(bytes.Clone(preimage), 0), signature)
		f.Add(preimage[:len(preimage)-1], signature)
	}
	f.Add([]byte(domain+"work-receipt/1\x00"), signature)
	f.Add([]byte(domain+"observation/1\x00\x0a\xff\xff\xff\xff\x0f"), []byte(nil))
	f.Add([]byte(nil), []byte(nil))
	f.Fuzz(func(t *testing.T, preimage, signature []byte) {
		if len(preimage) > fuzzMaxInput || len(signature) > fuzzMaxInput {
			return
		}
		checkCommitted(t, func() (committedReport, error) { return DecodeCommittedReceipt(preimage, signature) }, preimage, signature)
		checkCommitted(t, func() (committedReport, error) { return DecodeCommittedObservation(preimage, signature) }, preimage, signature)
	})
}
