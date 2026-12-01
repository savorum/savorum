package boundedhtml

// upstreamChecksums are the SHA-256 digests of the golang.org/x/net/html files
// this package maintains. Unrelated x/net releases pass without changes; edits
// to these files fail the upstream tracking test until audited.
var upstreamChecksums = map[string]string{
	"const.go":   "44c814afac4b0206a4f2af92607f93a72b93919ec2c3884d372edcdc24507584",
	"doctype.go": "b629b17ed04bcab8d832d8caaee00f458c180fd31b6838e318a439a4bf87fffe",
	"foreign.go": "d227ce6839726bb85fc88ec95df265901da8a04d7e2f7261101bdc7b4d1af1ad",
	"node.go":    "3acf739c450f61abd0fc45ccb19e4ddde2982b798791037a6a03c78603b6176f",
	"parse.go":   "5ce8bf09eee2642e6d08ff4dcdd827fc7f51e2f943c744f901a874956056a2b2",
}
