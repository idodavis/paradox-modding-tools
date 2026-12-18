package agent

import (
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// An EndedTurn is what a turn did to the files.
type EndedTurn struct {
	// Reviews are the files it changed, each with its changes alone.
	Reviews []Review `json:"reviews"`

	// NewFindings are the findings those files have now and did not have before it, by the file's
	// path. UnjudgedCount is how many files were left out, as too much text for one turn.
	NewFindings   map[string][]document.Finding `json:"newFindings"`
	UnjudgedCount int                           `json:"unjudgedCount"`

	// RestoredPaths are the files of the game or of an external mod that PMT has put back as they
	// were. ChangedPaths are those it could not, since it did not have what they held.
	RestoredPaths []string `json:"restoredPaths"`
	ChangedPaths  []string `json:"changedPaths"`
}

// BeginTurn is called right before a prompt is sent to a running agent, by the RunID of its
// StartedAgent, and returns the id of the turn. What changes on disk from then on is the agent's,
// until EndTurn. Without an open workspace no turn begins, which is an error.
func (s *Service) BeginTurn(runID string) (string, error) {
	turn := &runningTurn{id: rand.Text(), runID: runID, named: map[string]bool{}}
	err := s.reviews.run(func(open *workspace.OpenWorkspace) error {
		running, ok := s.lookupRunning(runID)
		if !ok {
			return errors.New("the agent has ended")
		}
		turn.planFolders = running.planFolders

		return s.reviews.beginTurn(open, turn)
	})

	return turn.id, err
}

// NoteFiles is called with each file that an agent says it is about to change, or has changed. They
// are then under review before the turn ends, one outside the workspace too. It returns the paths
// of files of the game or of an external mod that the agent had changed and PMT has put back.
func (s *Service) NoteFiles(turnID string, paths []string) ([]string, error) {
	var restored []string
	err := s.reviews.run(func(open *workspace.OpenWorkspace) error {
		turn, err := s.reviews.lookupTurn(turnID)
		if err != nil {
			return err
		}

		var noteErrors []error
		for _, path := range paths {
			turn.named[files.FoldPath(path)] = true
			if s.reviews.readOnly.has(path) {
				noteErrors = append(noteErrors, s.reviews.readOnly.hold(path))
			} else {
				noteErrors = append(noteErrors, s.reviews.settle(open, path, nil))
			}
		}

		restored, err = s.reviews.readOnly.restore()

		return errors.Join(append(noteErrors, err)...)
	})

	return restored, err
}

// EndTurn is called once an agent has answered a prompt, and returns what the turn did. A turn ends
// without it where its agent ends or its workspace closes.
func (s *Service) EndTurn(turnID string) (EndedTurn, error) {
	var ended EndedTurn
	err := s.reviews.run(func(open *workspace.OpenWorkspace) error {
		turn, err := s.reviews.lookupTurn(turnID)
		if err != nil {
			return err
		}

		ended, err = s.reviews.endTurn(open, turn)

		return err
	})

	return ended, err
}

// endTurns ends the turns of an agent that has ended. What they did is in the reviews.
func (s *Service) endTurns(runID string) {
	if s.workspace.FindOpenWorkspace() == nil {
		return
	}

	err := s.reviews.run(func(open *workspace.OpenWorkspace) error {
		var endErrors []error
		for _, turn := range slices.Clone(s.reviews.turns) {
			if turn.runID == runID {
				_, err := s.reviews.endTurn(open, turn)
				endErrors = append(endErrors, err)
			}
		}

		return errors.Join(endErrors...)
	})
	if err != nil {
		s.app.Logger.Error("end the turns of an agent", "error", err)
	}
}

// prepareCopy makes the copy of the open workspace's folders, which takes long the first time, so
// that the first turn does not wait for it.
func (s *Service) prepareCopy() {
	err := s.reviews.run(func(open *workspace.OpenWorkspace) error {
		if s.reviews.copied != nil {
			return nil
		}

		return s.reviews.refreshCopy(open)
	})
	if err != nil && s.workspace.FindOpenWorkspace() != nil {
		s.app.Logger.Error("copy the folders of the workspace", "error", err)
	}
}

// openReviews are the reviews of the open workspace and the turns that run in it. mu is held
// through each call of it, and always before a lock of the workspace service.
type openReviews struct {
	app       *application.App
	workspace *workspace.Service
	folders   app.Folders

	mu sync.Mutex

	// workspaceID is the id of the workspace that all below is of, and "" for none.
	workspaceID string

	// files are the files under review and, while turns run, every other whose newest text is not
	// the copy's. They are by folded path, and texts holds the texts of each.
	files map[string]*fileReview
	texts textFolder

	// replaced are the reviews that an undo, or the user's own typing, took away.
	replaced []replacedReview

	turns []*runningTurn

	// copied and readOnly are as they were when the first of the turns began.
	copied   *folderCopy
	readOnly *readOnlyFiles

	// isChanged is whether a review changed since EventReviewsChanged was last sent, and
	// isUnwritten whether one did since the index was written.
	isChanged   bool
	isUnwritten bool
}

// A runningTurn is an agent at work on a prompt.
type runningTurn struct {
	id    string
	runID string

	// planFolders are where its agent writes plans, which are no change to review.
	planFolders []string

	// named holds the folded path of each file its agent says it changes.
	named map[string]bool
}

// A replacedReview is a review as it was before a change that is not an agent's took some of it
// away. Newest is the hash of the file's text after that. The review is there again once the file
// has its text from before, as where the user undoes an undo.
type replacedReview struct {
	review fileReview
	newest string
}

// run brings the reviews up to date with the files, and then does what it is given. It is an error
// where no workspace is open.
func (r *openReviews) run(work func(open *workspace.OpenWorkspace) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	open, err := r.sync()
	if err == nil {
		err = work(open)
	}

	if r.isChanged {
		r.isChanged, r.isUnwritten = false, true
		r.app.Event.Emit(EventReviewsChanged)
	}

	return err
}

// sync takes in what has changed since the last call: another workspace, what the user did through
// PMT, and the files under review.
func (r *openReviews) sync() (*workspace.OpenWorkspace, error) {
	open, userEdits, err := r.workspace.TakeUserEdits()
	workspaceID := ""
	if err == nil {
		workspaceID = open.ID
	}
	if workspaceID != r.workspaceID {
		err = errors.Join(err, r.write())
		r.read(workspaceID)
	}
	if err != nil {
		return nil, err
	}

	for _, userEdit := range userEdits {
		if err := r.applyUserEdit(open, userEdit); err != nil {
			return nil, err
		}
	}

	for foldedPath, review := range r.files {
		if err := r.settle(open, review.Path, nil); err != nil {
			return nil, err
		}

		isReplaced := func(replaced replacedReview) bool { return files.FoldPath(replaced.review.Path) == foldedPath }
		if len(r.turns) == 0 && len(review.Turns) == 0 && !slices.ContainsFunc(r.replaced, isReplaced) {
			delete(r.files, foldedPath)
		}
	}

	return open, nil
}

// read has the reviews be those kept of a workspace, or with "" none.
func (r *openReviews) read(workspaceID string) {
	r.workspaceID, r.isChanged = workspaceID, true
	r.files, r.replaced, r.turns, r.copied, r.readOnly = map[string]*fileReview{}, nil, nil, nil, nil
	if workspaceID == "" {
		return
	}

	// There are none where nothing is kept, or where another release of PMT kept it.
	var kept []fileReview
	r.texts = textFolder(filepath.Join(resolveReviews(r.folders), workspaceID))
	_ = files.ReadGob(r.texts.resolveIndex(), &kept)
	for _, review := range kept {
		r.files[files.FoldPath(review.Path)] = &review
		r.allow(&review)
	}
}

// write keeps the reviews on disk where they have changed, and deletes the texts of those that
// ended.
func (r *openReviews) write() error {
	if !r.isUnwritten || r.workspaceID == "" {
		return nil
	}
	r.isUnwritten = false

	var kept []fileReview
	wanted := map[string]bool{}
	setWanted := func(review fileReview) {
		wanted[review.Newest] = true
		for _, turn := range review.Turns {
			wanted[turn.Before] = true
		}
	}
	for _, review := range r.files {
		setWanted(*review)
		if len(review.Turns) > 0 {
			kept = append(kept, *review)
		}
	}
	for _, replaced := range r.replaced {
		setWanted(replaced.review)
	}

	return errors.Join(files.WriteGob(r.texts.resolveIndex(), kept), r.texts.deleteOld(wanted))
}

// resolveReviews returns the folder that holds the reviews of each workspace, by its id.
func resolveReviews(folders app.Folders) string { return filepath.Join(folders.Config, "reviews") }

// resolveCopies returns the folder that holds the copy of each workspace's folders, by its id.
func resolveCopies(folders app.Folders) string { return filepath.Join(folders.Cache, "copies") }

// deleteGone deletes what is kept for workspaces that PMT no longer has.
func (r *openReviews) deleteGone(workspaces []app.Workspace) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var deleteErrors []error
	for _, folder := range slices.Concat(listFolders(resolveReviews(r.folders)), listFolders(resolveCopies(r.folders))) {
		isOf := func(workspace app.Workspace) bool { return workspace.ID == filepath.Base(folder) }
		if !slices.ContainsFunc(workspaces, isOf) {
			deleteErrors = append(deleteErrors, os.RemoveAll(folder))
		}
	}

	return errors.Join(deleteErrors...)
}

// applyUserEdit takes in what the user did to a file or a folder through PMT. A file that is under
// no review matters only while turns run, where it tells the user's changes from the agent's.
func (r *openReviews) applyUserEdit(open *workspace.OpenWorkspace, userEdit workspace.UserEdit) error {
	switch userEdit.Work {
	case loadorder.WorkEdit:
		return r.applyTyping(open, userEdit)

	case loadorder.WorkMove:
		isTrashed := files.IsUnder(r.folders.Trash, userEdit.NewPath)
		if !isTrashed && r.move(userEdit.Path, userEdit.NewPath) {
			return nil
		}

		return errors.Join(r.applyDisk(open, userEdit.Path), r.applyDisk(open, userEdit.NewPath))

	case loadorder.WorkCopy:
		return r.applyDisk(open, userEdit.NewPath)
	}

	return r.applyDisk(open, userEdit.Path)
}

func (r *openReviews) applyTyping(open *workspace.OpenWorkspace, userEdit workspace.UserEdit) error {
	review, isKnown := r.files[files.FoldPath(userEdit.Path)]
	if !isKnown && len(r.turns) == 0 {
		return nil
	}

	newest, err := open.ReadNewestText(userEdit.Path)
	if err != nil {
		return err
	}

	// What was typed has the encoding of the file it was typed in.
	before, after := newest, newest
	before.Text, after.Text = userEdit.Before, userEdit.After
	if isGone(newest) {
		before, after = files.NewText(userEdit.Path, before.Text), files.NewText(userEdit.Path, after.Text)
	}
	if !isKnown {
		if review, err = r.track(userEdit.Path, toReviewText(before)); err != nil {
			return err
		}
	}

	// What the text was before the user typed, where PMT knew it otherwise, is the agent's.
	owner, _ := r.findOwner(userEdit.Path, nil)
	if err := r.applyChange(review, toReviewText(before), owner); err != nil {
		return err
	}

	return r.applyChange(review, toReviewText(after), "")
}

// applyDisk takes what the disk has at and below a path as the user's.
func (r *openReviews) applyDisk(open *workspace.OpenWorkspace, path string) error {
	if len(r.turns) > 0 {
		if err := r.copied.refresh([]files.FileChange{{Path: path}}); err != nil {
			return err
		}
	}

	for _, review := range r.files {
		if !files.IsWithin(path, review.Path) {
			continue
		}

		newest, err := open.ReadNewestText(review.Path)
		if err != nil {
			return err
		}
		if err := r.applyChange(review, toReviewText(newest), ""); err != nil {
			return err
		}
	}

	return nil
}

// move has what is known of the files at and below a path be of those at a new one, and reports
// whether there were any.
func (r *openReviews) move(path, newPath string) bool {
	moved := len(r.turns) > 0 && r.copied.move(path, newPath)
	for foldedPath, review := range maps.Clone(r.files) {
		if !files.IsWithin(path, review.Path) {
			continue
		}

		delete(r.files, foldedPath)
		review.Path = movePath(path, newPath, review.Path)
		r.files[files.FoldPath(review.Path)] = review
		moved, r.isChanged = true, true
	}

	return moved
}

// track returns what is known of a file. Where that is nothing yet, the file has the text it had
// when it was copied, or the given one where the copy does not tell.
func (r *openReviews) track(path string, text files.Text) (*fileReview, error) {
	foldedPath := files.FoldPath(path)
	if review, ok := r.files[foldedPath]; ok {
		return review, nil
	}

	if copied, ok := r.copied.readText(path); ok {
		text = copied
	}
	newest, err := r.texts.write(text)
	if err != nil {
		return nil, err
	}
	r.files[foldedPath] = &fileReview{Path: path, Newest: newest}

	return r.files[foldedPath], nil
}

// A diskFile is the size of a file and when it was last changed, and both -1 where it is gone.
type diskFile struct{ size, changedAt int64 }

// settle takes in what has become of a file since it was last known: a change of the turn it is
// of, or the user's where none runs. ending is the turn that is ending, and nil for none.
func (r *openReviews) settle(open *workspace.OpenWorkspace, path string, ending *runningTurn) error {
	owner, isKnown := r.findOwner(path, ending)
	isPlan := slices.ContainsFunc(r.turns, func(turn *runningTurn) bool {
		return slices.ContainsFunc(turn.planFolders, func(folder string) bool { return files.IsWithin(folder, path) })
	})
	if !isKnown || isPlan {
		return nil
	}

	disk := diskFile{size: -1, changedAt: -1}
	if stat, err := os.Stat(path); err == nil {
		disk = diskFile{size: stat.Size(), changedAt: stat.ModTime().UnixNano()}
	}
	if review, ok := r.files[files.FoldPath(path)]; ok && review.disk == disk {
		return nil
	}

	// A folder, a file that is no text and one that another program still writes are passed over.
	newest, err := open.ReadNewestText(path)
	if err != nil {
		return nil
	}

	review, err := r.track(path, toReviewText(newest))
	if err != nil {
		return err
	}
	review.disk = disk

	return r.applyChange(review, toReviewText(newest), owner)
}

// findOwner returns the id of the turn that a change of a file is of, and "" for the user's. While
// turns run together it is that of the one that named the file, else of the one that is ending, and
// it returns false where neither tells.
func (r *openReviews) findOwner(path string, ending *runningTurn) (string, bool) {
	foldedPath := files.FoldPath(path)
	for _, turn := range r.turns {
		if turn.named[foldedPath] {
			return turn.id, true
		}
	}

	switch {
	case ending != nil:
		return ending.id, true
	case len(r.turns) == 1:
		return r.turns[0].id, true
	}

	return "", len(r.turns) == 0
}

// applyChange takes in the newest text of a file, as changed by a turn or with "" by the user. What
// the user changes is changed in the text before each turn too, so that it is never under review.
func (r *openReviews) applyChange(review *fileReview, newest files.Text, turnID string) error {
	hash, err := r.texts.write(newest)
	if err != nil || hash == review.Newest {
		return err
	}

	if turnID == "" && r.restoreReplaced(review, hash) {
		return nil
	}

	texts, err := r.readTexts(review)
	if err != nil {
		return err
	}

	after, known := *review, texts[len(texts)-1]
	after.Turns = slices.Clone(review.Turns)
	first := 0
	if position := after.findTurn(turnID); position >= 0 {
		first = position + 1
	} else if turnID != "" {
		after.Turns = append(after.Turns, turnText{TurnID: turnID, Before: review.Newest})
		texts = append(texts, known)
		first = len(texts) - 1
	}

	for position := first; position < len(texts)-1; position++ {
		texts[position] = merge(known, texts[position], newest)
		if turnID == "" && isGone(newest) {
			texts[position] = newest // the user's delete of a file answers its review
		}
	}
	texts[len(texts)-1] = newest

	if err := r.writeTexts(&after, texts); err != nil {
		return err
	}

	if turnID == "" && len(after.Turns) < len(review.Turns) {
		r.replace(review, after)
	} else {
		*review = after
	}

	return nil
}

// replace puts a review in the place of another, which restoreReplaced can bring back.
func (r *openReviews) replace(review *fileReview, after fileReview) {
	r.replaced = append(r.replaced, replacedReview{review: *review, newest: after.Newest})
	*review = after
}

// restoreReplaced brings back the review that a change took away, where the file has the text of
// before that again, and reports whether there was one.
func (r *openReviews) restoreReplaced(review *fileReview, newest string) bool {
	for position, replaced := range slices.Backward(r.replaced) {
		isOfFile := files.FoldPath(replaced.review.Path) == files.FoldPath(review.Path)
		if isOfFile && replaced.newest == review.Newest && replaced.review.Newest == newest {
			*review = replaced.review
			r.replaced = slices.Delete(r.replaced, position, position+1)
			r.isChanged = true

			return true
		}
	}

	return false
}

// readTexts returns the text of a file before each of its turns, and then its newest.
func (r *openReviews) readTexts(review *fileReview) ([]files.Text, error) {
	var texts []files.Text
	for _, turn := range review.Turns {
		text, err := r.texts.read(turn.Before)
		if err != nil {
			return nil, err
		}
		texts = append(texts, text)
	}

	newest, err := r.texts.read(review.Newest)

	return append(texts, newest), err
}

// writeTexts gives a review the texts of readTexts, as they have become. A turn that changes
// nothing any more is left out, and every one where the file is as it was before the first.
func (r *openReviews) writeTexts(review *fileReview, texts []files.Text) error {
	var turns []turnText
	last := len(texts) - 1
	for position, turn := range review.Turns {
		if isSame(texts[position], texts[position+1]) || isSame(texts[0], texts[last]) {
			continue
		}

		before, err := r.texts.write(texts[position])
		if err != nil {
			return err
		}
		turns = append(turns, turnText{TurnID: turn.TurnID, Before: before})
	}

	newest, err := r.texts.write(texts[last])
	if err != nil {
		return err
	}

	r.isChanged = r.isChanged || len(review.Turns) > 0
	review.Turns, review.Newest = turns, newest
	if len(turns) > 0 {
		r.allow(review)
	}

	return nil
}

// allow has the user be able to change a file that an agent could, though it is in no workspace.
func (r *openReviews) allow(review *fileReview) {
	if r.workspace.VerifyWritable(review.Path) != nil {
		r.workspace.AllowPath(review.Path)
	}
}

func (r *openReviews) lookupTurn(turnID string) (*runningTurn, error) {
	position := slices.IndexFunc(r.turns, func(turn *runningTurn) bool { return turn.id == turnID })
	if position < 0 {
		return nil, fmt.Errorf("the turn %s is not running", turnID)
	}

	return r.turns[position], nil
}

// beginTurn adds a turn. Where no other runs, what is on disk now is the user's, so the copy is
// brought up to date.
func (r *openReviews) beginTurn(open *workspace.OpenWorkspace, turn *runningTurn) error {
	if len(r.turns) > 0 {
		r.turns = append(r.turns, turn)

		return nil
	}

	if err := r.refreshCopy(open); err != nil {
		return err
	}
	r.readOnly = newReadOnlyFiles(open)

	// What is typed and not saved is in no copy.
	for _, path := range r.workspace.ListUnsavedTexts() {
		if err := r.settle(open, path, nil); err != nil {
			return err
		}
	}
	r.turns = append(r.turns, turn)

	return nil
}

func (r *openReviews) refreshCopy(open *workspace.OpenWorkspace) error {
	r.copied = openCopy(filepath.Join(resolveCopies(r.folders), open.ID), open.ListOwnFolders())
	fileChanges, err := r.copied.listDiskChanges()
	if err != nil {
		return err
	}

	return r.copied.refresh(fileChanges)
}

// endTurn takes a turn away, with what it changed that nothing has told of yet.
func (r *openReviews) endTurn(open *workspace.OpenWorkspace, turn *runningTurn) (EndedTurn, error) {
	fileChanges, err := r.copied.listDiskChanges()
	if err != nil {
		return EndedTurn{}, err
	}

	var settleErrors []error
	for _, fileChange := range fileChanges {
		if _, isText := r.copied.readText(fileChange.Path); isText {
			settleErrors = append(settleErrors, r.settle(open, fileChange.Path, turn))
		}
	}
	for _, review := range r.files {
		settleErrors = append(settleErrors, r.settle(open, review.Path, turn))
	}
	r.turns = slices.DeleteFunc(r.turns, func(other *runningTurn) bool { return other == turn })

	var ended EndedTurn
	var restoreErr, changedErr, describeErr, judgeErr error
	ended.RestoredPaths, restoreErr = r.readOnly.restore()
	ended.ChangedPaths, changedErr = r.readOnly.listChanged()
	ended.Reviews, describeErr = r.describe(turn.id)
	judgeErr = r.judge(open, turn, &ended)

	return ended, errors.Join(append(settleErrors, restoreErr, changedErr, describeErr, judgeErr)...)
}

// judge fills in the findings a turn has added to the files it changed.
func (r *openReviews) judge(open *workspace.OpenWorkspace, turn *runningTurn, ended *EndedTurn) error {
	const limit = 16 << 20 // of text, each file of which is held parsed twice

	found, err := r.find(ReviewFilter{TurnID: turn.id})
	if err != nil {
		return err
	}

	size, before, after := 0, map[string]files.Text{}, map[string]files.Text{}
	for _, review := range found {
		texts, err := r.readTexts(review)
		if err != nil {
			return err
		}

		first, last, _ := review.findRange(turn.id)
		if size += len(texts[last].Text); size > limit {
			size -= len(texts[last].Text)
			ended.UnjudgedCount++

			continue
		}
		before[review.Path], after[review.Path] = texts[first], texts[last]
	}

	ended.NewFindings = map[string][]document.Finding{}
	orderBefore, orderAfter := open.LoadOrder.ReplaceTexts(before), open.LoadOrder.ReplaceTexts(after)
	for path := range after {
		counts := map[string]int{}
		for _, finding := range orderBefore.JudgeFile(path) {
			counts[describeFinding(finding)]++
		}

		for _, finding := range orderAfter.JudgeFile(path) {
			if counts[describeFinding(finding)]--; counts[describeFinding(finding)] < 0 {
				ended.NewFindings[path] = append(ended.NewFindings[path], finding)
			}
		}
	}

	return nil
}

// describeFinding returns a finding's check and its sentence, which are the same wherever in its
// file it has moved to.
func describeFinding(finding document.Finding) string {
	return finding.Check + ": " + document.JoinSentence(finding.Sentence)
}
