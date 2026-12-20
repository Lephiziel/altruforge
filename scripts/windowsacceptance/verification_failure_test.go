package main

import (
 "context"
 "crypto/sha256"
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/Lephiziel/altruforge/internal/store"
)

func TestFailedVerificationProjectionIsReadOnlyAndExcludesPrivateReview(t *testing.T) {
 root := t.TempDir()
 path := filepath.Join(root,"runs.sqlite")
 db, err := store.Open(path)
 if err != nil { t.Fatal(err) }
 ctx := context.Background()
 if _,err=db.CreateWithLimits(ctx,verificationFailureRunID,1130*time.Second,1); err!=nil { t.Fatal(err) }
 states:=[]store.State{store.Preflighting,store.Selecting,store.Claiming,store.Preparing,store.Implementing,store.Verifying,store.Failed}
 for i,state:=range states {
  if _,err=db.Transition(ctx,verificationFailureRunID,state,string(rune('a'+i)),"run.state_changed",json.RawMessage(`{"reason":"verification_failed"}`));err!=nil {t.Fatal(err)}
 }
 checkpoint:=json.RawMessage(`{"verification_result":{"passed":false,"data":{"passed":false,"reason":"independent review blocked","candidate_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","changed_paths":["README.md"],"checks":[{"id":"fixture-check","required":true,"exit_code":0,"timed_out":false,"passed":true}],"review":{"blocked":true,"summary":"Marker is correct; publication is pending. ghp_syntheticcredential thr_private123"}}},"review_checkpoint_state":"session","review_thread_id":"private-thread-reference","private_notes":"private-notes"}`)
 if err=db.SaveCheckpoint(ctx,verificationFailureRunID,checkpoint,"checkpoint");err!=nil {t.Fatal(err)}
 if err=db.Close();err!=nil {t.Fatal(err)}
 workspace:=filepath.Join(root,"workspace")
 if err=os.Mkdir(workspace,0700);err!=nil {t.Fatal(err)}
 if err=os.WriteFile(filepath.Join(workspace,"README.md"),[]byte(verificationReadmeBase+"\n"+fixtureMarker+"\n"),0600);err!=nil {t.Fatal(err)}
 before,_:=os.ReadFile(path)
 p,err:=readVerificationFailure(path,workspace)
 if err!=nil {t.Fatal(err)}
 if p.Attempts!=1 || p.Limit!=1130 || p.FailureReason!="verification_failed" ||
  p.Reason!="independent_review_blocked" || !p.ReviewBlocked || !p.ReviewEvidence ||
  !p.OnlyReadme || len(p.Checks)!=1 || !p.Checks[0].Passed || !p.Readme.ExpectedAppend || p.Readme.MarkerLines!=1 {
  t.Fatalf("incorrect diagnostic projection: %+v",p)
 }
 encoded,_:=json.Marshal(p)
 for _,private:=range []string{"ghp_syntheticcredential","thr_private123","private-thread-reference","private-notes"} {
  if strings.Contains(string(encoded),private) {t.Fatalf("private checkpoint data exported: %q",private)}
 }
 after,_:=os.ReadFile(path)
 if sha256.Sum256(before)!=sha256.Sum256(after) {t.Fatal("inspection modified failed controller state")}
}

func TestReadmeProjectionDetectsEncodingWithoutExportingContent(t *testing.T) {
 root:=t.TempDir()
 data:=append([]byte{0xef,0xbb,0xbf},[]byte(verificationReadmeBase+fixtureMarker+"\n")...)
 if err:=os.WriteFile(filepath.Join(root,"README.md"),data,0600);err!=nil {t.Fatal(err)}
 p:=projectReadme(root)
 if !p.Available || !p.UTF8BOM || !p.ValidUTF8 || p.OriginalPrefix || p.MarkerLines!=1 {t.Fatalf("incorrect BOM projection: %+v",p)}
 if got:=projectedVerificationReason("private provider text");got!="unclassified_reason" {t.Fatal("unclassified reason exported")}
}
