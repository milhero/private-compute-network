package demo

import (
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// work is a job of a made-up project.
type work struct {
	project, name, image string
	kind                 api.Kind
	// takes is how long it runs on the fastest device.
	takes time.Duration
	cpus  float64
	mem   api.Bytes
	log   []string
	// fails is how the log ends when the job fails.
	fails string
}

func (w work) spec() api.JobSpec {
	s := api.JobSpec{
		Project: w.project, Name: w.name, Kind: w.kind, Image: w.image, Run: "make " + w.name,
		Resources: api.Resources{CPUs: w.cpus, Memory: w.mem}, Timeout: api.Duration(30 * time.Minute),
	}
	s.ApplyDefaults()
	return s
}

// output is the log up to a share of the run.
func (w work) output(share float64) string {
	n := int(share * float64(len(w.log)))
	if n <= 0 {
		return ""
	}
	return strings.Join(w.log[:min(n, len(w.log))], "\n") + "\n"
}

func find(project, name string) (work, bool) {
	for _, w := range works {
		if w.project == project && w.name == name {
			return w, true
		}
	}
	return work{}, false
}

var works = []work{
	{
		project: "shop", name: "test", image: "node:22", takes: 4 * time.Minute, cpus: 4, mem: 4 * api.GiB,
		log: lines(`
$ npm ci
added 612 packages in 9s
$ npm test

> shop@2.8.0 test
> vitest run

 ✓ src/cart/total.test.ts (14 tests) 38ms
 ✓ src/cart/discount.test.ts (22 tests) 51ms
 ✓ src/checkout/address.test.ts (18 tests) 214ms
 ✓ src/checkout/payment.test.ts (31 tests) 902ms
 ✓ src/catalog/search.test.ts (27 tests) 1311ms
 ✓ src/catalog/filter.test.ts (19 tests) 266ms
 ✓ src/account/login.test.ts (12 tests) 744ms
 ✓ src/orders/history.test.ts (16 tests) 498ms
 ✓ src/orders/invoice.test.ts (9 tests) 1120ms

 Test Files  9 passed (9)
      Tests  168 passed (168)`),
		fails: " FAIL  src/checkout/payment.test.ts > declines an expired card\nAssertionError: expected 'accepted' to be 'declined'\n",
	},
	{
		project: "shop", name: "browser", image: "mcr.microsoft.com/playwright:v1.55.0", takes: 9 * time.Minute, cpus: 6, mem: 6 * api.GiB,
		log: lines(`
$ npm ci
added 612 packages in 8s
$ npx playwright test
Running 24 tests using 6 workers

  ✓   1 [chromium] › cart.spec.ts:8 › adds an item (2.1s)
  ✓   2 [chromium] › cart.spec.ts:21 › removes an item (1.8s)
  ✓   3 [webkit] › cart.spec.ts:8 › adds an item (3.4s)
  ✓   4 [firefox] › cart.spec.ts:8 › adds an item (2.9s)
  ✓   5 [chromium] › checkout.spec.ts:12 › pays by card (6.2s)
  ✓   6 [webkit] › checkout.spec.ts:12 › pays by card (8.7s)
  ✓   7 [firefox] › checkout.spec.ts:12 › pays by card (7.5s)
  ✓   8 [chromium] › search.spec.ts:5 › finds by name (1.6s)
  ✓   9 [chromium] › search.spec.ts:19 › says when nothing matches (1.4s)

  24 passed (8.4m)`),
		fails: "  1) [webkit] › checkout.spec.ts:12 › pays by card\n     Error: Timed out 5000ms waiting for expect(locator).toBeVisible()\n",
	},
	{
		project: "shop", name: "build", image: "node:22", kind: api.KindBuild, takes: 150 * time.Second, cpus: 4, mem: 4 * api.GiB,
		log: lines(`
$ npm ci
added 612 packages in 9s
$ npm run build
vite v7.1.4 building for production...
✓ 1384 modules transformed.
dist/index.html                   0.94 kB
dist/assets/index-B3kX9f2a.css   48.12 kB
dist/assets/index-Dq81LmZe.js   312.55 kB
✓ built in 41.27s`),
		fails: "src/orders/invoice.ts:41:9 - error TS2322: Type 'undefined' is not assignable to type 'string'.\n",
	},
	{
		project: "api", name: "test", image: "golang:1.27", takes: 200 * time.Second, cpus: 4, mem: 4 * api.GiB,
		log: lines(`
$ go vet ./...
$ go test -race ./...
ok  	example.com/api/auth	2.418s
ok  	example.com/api/billing	6.907s
ok  	example.com/api/mail	0.412s
ok  	example.com/api/orders	11.236s
ok  	example.com/api/search	4.880s
ok  	example.com/api/store	19.754s
ok  	example.com/api/web	8.033s`),
		fails: "--- FAIL: TestRefundTwice (0.21s)\n    refund_test.go:58: second refund went through\nFAIL\texample.com/api/billing\t6.907s\n",
	},
	{
		project: "api", name: "lint", image: "golang:1.27", takes: 40 * time.Second, cpus: 2, mem: 2 * api.GiB,
		log: lines(`
$ staticcheck ./...
$ gofmt -l .
no problems found`),
		fails: "orders/export.go:77:2: this value of err is never used (SA4006)\n",
	},
	{
		project: "trailer", name: "render", image: "node:22", kind: api.KindVideo, takes: 14 * time.Minute, cpus: 8, mem: 8 * api.GiB,
		log: lines(`
$ npx remotion render Trailer out/trailer.mp4
Bundled code in 6.1s
Rendering frames, 8 at a time
Rendered 300/1800
Rendered 600/1800
Rendered 900/1800
Rendered 1200/1800
Rendered 1500/1800
Rendered 1800/1800
Encoded 1800/1800
out/trailer.mp4  38.4 MB`),
		fails: "Error: Could not load assets/scene-04.png\n",
	},
}

func lines(s string) []string { return strings.Split(strings.TrimPrefix(s, "\n"), "\n") }
