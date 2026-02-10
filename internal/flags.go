package internal

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"k8s.io/apimachinery/pkg/types"
)

type ArrayFlags []string

func (a *ArrayFlags) String() string {
	return strings.Join(*a, ",")
}

func (a *ArrayFlags) Set(value string) error {
	*a = append(*a, value)
	return nil
}

type RegexpArrayFlags []*regexp.Regexp

func (re *RegexpArrayFlags) String() string {
	s := []string{}
	for _, r := range *re {
		s = append(s, r.String())
	}
	return strings.Join(s, ",")
}

func (re *RegexpArrayFlags) Set(value string) error {
	r, err := regexp.Compile(value)
	if err != nil {
		fmt.Fprintf(os.Stderr, "unable parse ignored images regex: %s", err.Error())
		os.Exit(1)
	}
	*re = append(*re, r)
	return nil
}

type NamespacedNameArrayFlags []types.NamespacedName

func (n *NamespacedNameArrayFlags) String() string {
	s := []string{}
	for _, nn := range *n {
		s = append(s, nn.Namespace+"/"+nn.Name)
	}
	return strings.Join(s, ",")
}

func (n *NamespacedNameArrayFlags) Set(value string) error {
	parts := strings.SplitN(value, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("invalid format %q, expected namespace/name", value)
	}
	*n = append(*n, types.NamespacedName{Namespace: parts[0], Name: parts[1]})
	return nil
}
