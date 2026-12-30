scripts/build puts the small holder program (cmd/inout-hold) in this folder of
the build, through go build's -overlay, so nothing is ever written here. A
plain go build has only this file, and `inout hold` then does the job itself.
