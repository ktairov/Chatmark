package chatgptauth

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsCredentialACLRejectsSharedAccess(t *testing.T) {
	user, err := currentUserSID()
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range []struct {
		name, acl            string
		directory, permitted bool
	}{
		{"private", "D:P(A;;FA;;;" + user.String() + ")(A;;FA;;;SY)(A;;FA;;;BA)", false, true},
		{"null ACL", "D:NO_ACCESS_CONTROL", false, false},
		{"shared credential reads", "D:(A;;FR;;;WD)", false, false},
		{"shared directory reads", "D:(A;;FR;;;WD)", true, true},
		{"shared directory deletion", "D:(A;;0x40;;;WD)", true, false},
		{"shared directory writes", "D:(A;;FW;;;WD)", true, false},
	} {
		t.Run(example.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(example.acl)
			if err != nil {
				t.Fatal(err)
			}
			if err := verifyCredentialACL(sd, user, example.directory); (err == nil) != example.permitted {
				t.Fatalf("Unexpected access control result: %v", err)
			}
		})
	}
}
