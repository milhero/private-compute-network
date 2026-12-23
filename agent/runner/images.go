package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/registry"
)

// refreshAfter is how long a pulled image counts as current. Tags such as node:22 move on, and two
// devices should not run the same job in versions that are months apart.
const refreshAfter = 24 * time.Hour

// pullLimit ends a pull that hangs; without it a job would wait forever for its image.
const pullLimit = 30 * time.Minute

// imageNote is what a device remembers about an image.
type imageNote struct {
	// Digest is the version the note is about. Its registry has handed it out to somebody without a
	// login. The note says nothing about another version, which somebody else on this machine may have
	// put in its place. Empty for a toolbox, which comes from the hub.
	Digest string `json:"digest,omitempty"`
	// Own is set for an image pcn fetched. Only these are refreshed and deleted: an image that was
	// here before belongs to someone else on this machine.
	Own    bool      `json:"own,omitempty"`
	Used   time.Time `json:"used,omitzero"`
	Pulled time.Time `json:"pulled,omitzero"`
}

func (n imageNote) isAbout(img runtime.Image) bool {
	return n.Digest == "" || slices.Contains(img.Digests, n.Digest)
}

// imageNotes reads ImageLog. Without a readable one no image counts as pcn's own.
func (r *Runner) imageNotes() map[string]imageNote {
	m := map[string]imageNote{}
	b, err := os.ReadFile(r.ImageLog)
	if err != nil || json.Unmarshal(b, &m) != nil {
		return map[string]imageNote{}
	}
	return m
}

func (r *Runner) noteImages(change func(m map[string]imageNote)) {
	if r.ImageLog == "" {
		return
	}
	r.imageMu.Lock()
	defer r.imageMu.Unlock()
	m := r.imageNotes()
	change(m)
	b, err := json.MarshalIndent(m, "", "  ")
	if err == nil {
		tmp := r.ImageLog + ".new"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, r.ImageLog)
		}
	}
	if err != nil {
		r.logger().Warn("remember images", "err", err)
	}
}

func usedNow(ref string) func(m map[string]imageNote) {
	return func(m map[string]imageNote) {
		if n, ok := m[ref]; ok {
			n.Used = time.Now()
			m[ref] = n
		}
	}
}

// holdImage keeps an image from being deleted or replaced while a job needs it.
func (r *Runner) holdImage(ref string) (release func()) {
	r.imageMu.Lock()
	if r.imageUse == nil {
		r.imageUse = map[string]int{}
	}
	r.imageUse[ref]++
	r.imageMu.Unlock()
	return func() {
		r.noteImages(usedNow(ref))
		r.imageMu.Lock()
		if r.imageUse[ref]--; r.imageUse[ref] <= 0 {
			delete(r.imageUse, ref)
		}
		r.imageMu.Unlock()
	}
}

// holders is how many jobs need an image right now.
func (r *Runner) holders(ref string) int {
	r.imageMu.Lock()
	defer r.imageMu.Unlock()
	return r.imageUse[ref]
}

// imageMutex makes jobs that need the same image fetch it one after the other, so only the first does.
func (r *Runner) imageMutex(ref string) *sync.Mutex {
	r.imageMu.Lock()
	defer r.imageMu.Unlock()
	if r.imageLock == nil {
		r.imageLock = map[string]*sync.Mutex{}
	}
	mu := r.imageLock[ref]
	if mu == nil {
		mu = &sync.Mutex{}
		r.imageLock[ref] = mu
	}
	return mu
}

// TrimImages deletes the images pcn fetched that no job has used for the given time and returns how
// many went.
func (r *Runner) TrimImages(ctx context.Context, unused time.Duration) int {
	n := 0
	for ref, note := range r.imageNotes() {
		if note.Own && time.Since(note.Used) >= unused && r.trimImage(ctx, ref) {
			n++
		}
	}
	return n
}

func (r *Runner) trimImage(ctx context.Context, ref string) bool {
	// The heartbeat waits for this, a job that is pulling the image does not.
	mu := r.imageMutex(ref)
	if !mu.TryLock() {
		return false
	}
	defer mu.Unlock()
	if r.holders(ref) > 0 {
		return false
	}
	if img, err := r.RT.InspectImage(ctx, ref); err == nil && r.imageNotes()[ref].isAbout(img) {
		// The engine refuses while a container uses the image, also one that is not pcn's.
		if err := r.RT.RemoveImage(ctx, ref); err != nil {
			r.logger().Info("image kept", "image", ref, "err", err)
			r.noteImages(usedNow(ref))
			return false
		}
	}
	r.noteImages(func(m map[string]imageNote) { delete(m, ref) })
	return true
}

// ensurePublic gets the public image of a job or a service: once per device, and again when the copy
// pcn pulled is older than refreshAfter. It returns what to run, which no moving tag can change, and
// its digest.
//
// A job may only run in what its registry gives to anybody. The engine is no judge of that: it pulls
// with the logins of this account, and it has the images that other projects built here. A job could
// name one of those and read what is in it.
func (r *Runner) ensurePublic(ctx context.Context, ref string, status func(string, ...any)) (id, digest string, err error) {
	// The hub checks this too. It is repeated here because the device is what would leak.
	if err := api.CheckImage(ref); err != nil {
		return "", "", err
	}
	allowed := r.Registries
	if len(allowed) == 0 {
		allowed = api.DefaultRegistries
	}
	if !api.RegistryAllowed(ref, allowed) {
		return "", "", fmt.Errorf("registry %s is not allowed on this device (registries in agent.yml)", api.ImageRegistry(ref))
	}
	mu := r.imageMutex(ref)
	mu.Lock()
	defer mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, pullLimit)
	defer cancel()

	if !r.RT.HasImage(ctx, ref) {
		return r.pullPublic(ctx, ref, "", status)
	}
	img, err := r.RT.InspectImage(ctx, ref)
	if err != nil {
		return "", "", err
	}
	note := r.imageNotes()[ref]
	if note.Digest == "" || !note.isAbout(img) {
		if len(img.Digests) == 0 {
			return "", "", fmt.Errorf("image %s was built on this device; jobs run only in images from a public registry", ref)
		}
		status("%s is on this device already, asking its registry", ref)
		if note.Digest, err = r.confirm(ctx, ref, img); err != nil {
			return "", "", fmt.Errorf("image %s on this device: %w", ref, err)
		}
		note.Own = false
		r.noteImages(func(m map[string]imageNote) { m[ref] = imageNote{Digest: note.Digest} })
	}
	if !note.Own || time.Since(note.Pulled) < refreshAfter || strings.Contains(ref, "@") || r.holders(ref) > 1 {
		return img.ID, note.Digest, nil
	}
	newest, err := r.publicDigest(ctx, ref)
	if err == nil && !slices.Contains(img.Digests, newest) {
		var newID, newDigest string
		if newID, newDigest, err = r.pullPublic(ctx, ref, newest, status); err == nil {
			if newID != img.ID {
				// The tag moved on; without a name the old version would stay forever.
				_ = r.RT.RemoveImage(ctx, img.ID)
			}
			return newID, newDigest, nil
		}
		// A pull that failed halfway through leaves the tag where it was. Anything else is refused.
		if now, ierr := r.RT.InspectImage(ctx, ref); ierr != nil || !note.isAbout(now) {
			return "", "", err
		}
	}
	if err != nil {
		status("no newer %s, using the one from earlier: %v", ref, err)
	}
	r.noteImages(func(m map[string]imageNote) {
		note.Used = time.Now()
		note.Pulled = note.Used
		m[ref] = note
	})
	return img.ID, note.Digest, nil
}

// pullPublic pulls ref after asking for it without a login. want is the digest it has now, if known.
func (r *Runner) pullPublic(ctx context.Context, ref, want string, status func(string, ...any)) (id, digest string, err error) {
	if want == "" {
		if want, err = r.publicDigest(ctx, ref); err != nil {
			return "", "", fmt.Errorf("image %s: %w", ref, err)
		}
	}
	status("pulling %s", ref)
	if err := r.RT.PullImage(ctx, ref); err != nil {
		return "", "", fmt.Errorf("pull %s: %w", ref, err)
	}
	img, err := r.RT.InspectImage(ctx, ref)
	if err != nil {
		return "", "", err
	}
	digest = want
	if !slices.Contains(img.Digests, want) {
		// The tag moved in between, or the engine asks a mirror.
		if digest, err = r.confirm(ctx, ref, img); err != nil {
			_ = r.RT.RemoveImage(ctx, ref)
			return "", "", fmt.Errorf("image %s: %w", ref, err)
		}
	}
	now := time.Now()
	r.noteImages(func(m map[string]imageNote) { m[ref] = imageNote{Digest: digest, Own: true, Used: now, Pulled: now} })
	return img.ID, digest, nil
}

// confirm returns the digest under which the registry of ref gives img to anybody.
func (r *Runner) confirm(ctx context.Context, ref string, img runtime.Image) (string, error) {
	err := registry.ErrNotPublic
	for _, d := range img.Digests {
		var got string
		if got, err = r.publicDigest(ctx, api.ImageRepository(ref)+"@"+d); err == nil && got == d {
			return d, nil
		}
	}
	return "", cmp.Or(err, registry.ErrNotPublic)
}

func (r *Runner) publicDigest(ctx context.Context, ref string) (string, error) {
	if r.PublicDigest != nil {
		return r.PublicDigest(ctx, ref)
	}
	var c registry.Client
	return c.Digest(ctx, ref)
}

// ImageLogIn is where the runner of a data folder remembers its images.
func ImageLogIn(data string) string { return filepath.Join(data, "images.json") }
