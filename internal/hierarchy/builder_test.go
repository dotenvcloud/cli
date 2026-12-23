package hierarchy

import (
	"testing"
)

const (
	testOrgName     = "org"
	testProject1    = "project1"
	testProject2    = "project2"
	testTarget1     = "target1"
	testTarget2     = "target2"
	testTarget1Path = "project1/target1"
	testEnv1        = "env1"
	testEnv2        = "env2"
	testEnv3        = "env3"
	testEnv1Path    = "project1/target1/env1"
	sortZebra       = "zebra"
	sortAlpha       = "alpha"
	sortBravo       = "bravo"
	sortCharlie     = "charlie"
	levelEnv        = "env"
	levelProject    = "project"
	levelTarget     = "target"
)

func TestNode_Walk(t *testing.T) {
	// Create a test hierarchy
	root := &Node{
		Type: NodeTypeOrganization,
		Name: testOrgName,
		Path: "/",
		Children: []*Node{
			{
				Type: NodeTypeProject,
				Name: testProject1,
				Path: testProject1,
				Children: []*Node{
					{
						Type: NodeTypeTarget,
						Name: testTarget1,
						Path: testTarget1Path,
						Children: []*Node{
							{
								Type:     NodeTypeEnvironment,
								Name:     testEnv1,
								Path:     testEnv1Path,
								Children: []*Node{},
							},
						},
					},
				},
			},
		},
	}

	// Test walking the tree
	var visited []string
	err := root.Walk(func(n *Node) error {
		visited = append(visited, n.Path)
		return nil
	})

	if err != nil {
		t.Errorf("Walk() error = %v", err)
	}

	expected := []string{"/", testProject1, testTarget1Path, testEnv1Path}
	if len(visited) != len(expected) {
		t.Errorf("Walk() visited %d nodes, expected %d", len(visited), len(expected))
	}

	for i, path := range expected {
		if i >= len(visited) || visited[i] != path {
			t.Errorf("Walk() visited[%d] = %v, want %v", i, visited[i], path)
		}
	}
}

func TestNode_Find(t *testing.T) {
	// Create a test hierarchy
	env := &Node{
		Type:     NodeTypeEnvironment,
		Name:     testEnv1,
		Path:     testEnv1Path,
		Children: []*Node{},
	}

	target := &Node{
		Type:     NodeTypeTarget,
		Name:     testTarget1,
		Path:     testTarget1Path,
		Children: []*Node{env},
	}

	project := &Node{
		Type:     NodeTypeProject,
		Name:     testProject1,
		Path:     testProject1,
		Children: []*Node{target},
	}

	root := &Node{
		Type:     NodeTypeOrganization,
		Name:     testOrgName,
		Path:     "/",
		Children: []*Node{project},
	}

	tests := []struct {
		name     string
		path     string
		wantNil  bool
		wantType NodeType
	}{
		{
			name:     "find root",
			path:     "/",
			wantType: NodeTypeOrganization,
		},
		{
			name:     "find project",
			path:     testProject1,
			wantType: NodeTypeProject,
		},
		{
			name:     "find target",
			path:     testTarget1Path,
			wantType: NodeTypeTarget,
		},
		{
			name:     "find environment",
			path:     testEnv1Path,
			wantType: NodeTypeEnvironment,
		},
		{
			name:    "find non-existent",
			path:    testProject2,
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := root.Find(tt.path)
			if tt.wantNil {
				if found != nil {
					t.Errorf("Find() = %v, want nil", found)
				}
			} else {
				if found == nil {
					t.Errorf("Find() = nil, want node")
				} else if found.Type != tt.wantType {
					t.Errorf("Find() type = %v, want %v", found.Type, tt.wantType)
				}
			}
		})
	}
}

func TestNode_CountDescendants(t *testing.T) {
	// Create a test hierarchy
	root := &Node{
		Type: NodeTypeOrganization,
		Name: testOrgName,
		Children: []*Node{
			{
				Type: NodeTypeProject,
				Name: testProject1,
				Children: []*Node{
					{
						Type: NodeTypeTarget,
						Name: testTarget1,
						Children: []*Node{
							{Type: NodeTypeEnvironment, Name: testEnv1, Children: []*Node{}},
							{Type: NodeTypeEnvironment, Name: testEnv2, Children: []*Node{}},
						},
					},
					{
						Type: NodeTypeTarget,
						Name: testTarget2,
						Children: []*Node{
							{Type: NodeTypeEnvironment, Name: testEnv3, Children: []*Node{}},
						},
					},
				},
			},
			{
				Type:     NodeTypeProject,
				Name:     testProject2,
				Children: []*Node{},
			},
		},
	}

	tests := []struct {
		name     string
		node     *Node
		expected int
	}{
		{
			name:     "root count",
			node:     root,
			expected: 7, // 2 projects + 2 targets + 3 envs
		},
		{
			name:     "project1 count",
			node:     root.Children[0],
			expected: 5, // 2 targets + 3 envs
		},
		{
			name:     "target1 count",
			node:     root.Children[0].Children[0],
			expected: 2, // 2 envs
		},
		{
			name:     "env1 count",
			node:     root.Children[0].Children[0].Children[0],
			expected: 0, // no children
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.node.CountDescendants(); got != tt.expected {
				t.Errorf("CountDescendants() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestNode_GetLeaves(t *testing.T) {
	// Create a test hierarchy
	env1 := &Node{Type: NodeTypeEnvironment, Name: testEnv1, Path: "p1/t1/env1", Children: []*Node{}}
	env2 := &Node{Type: NodeTypeEnvironment, Name: testEnv2, Path: "p1/t1/env2", Children: []*Node{}}
	env3 := &Node{Type: NodeTypeEnvironment, Name: testEnv3, Path: "p1/t2/env3", Children: []*Node{}}

	root := &Node{
		Type: NodeTypeOrganization,
		Name: testOrgName,
		Children: []*Node{
			{
				Type: NodeTypeProject,
				Name: testProject1,
				Children: []*Node{
					{
						Type:     NodeTypeTarget,
						Name:     testTarget1,
						Children: []*Node{env1, env2},
					},
					{
						Type:     NodeTypeTarget,
						Name:     testTarget2,
						Children: []*Node{env3},
					},
				},
			},
			{
				Type:     NodeTypeProject,
				Name:     testProject2,
				Children: []*Node{}, // Empty project is a leaf
			},
		},
	}

	leaves := root.GetLeaves()

	// Should have 4 leaves: 3 environments + 1 empty project
	if len(leaves) != 4 {
		t.Errorf("GetLeaves() returned %d leaves, want 4", len(leaves))
	}

	// Check that all leaves have no children
	for _, leaf := range leaves {
		if len(leaf.Children) > 0 {
			t.Errorf("GetLeaves() returned node %s with %d children", leaf.Name, len(leaf.Children))
		}
	}
}

func TestNode_SortChildren(t *testing.T) {
	// Create unsorted hierarchy
	root := &Node{
		Type: NodeTypeOrganization,
		Name: testOrgName,
		Children: []*Node{
			{Name: sortZebra, Children: []*Node{
				{Name: sortCharlie, Children: []*Node{}},
				{Name: sortAlpha, Children: []*Node{}},
				{Name: sortBravo, Children: []*Node{}},
			}},
			{Name: sortAlpha, Children: []*Node{}},
			{Name: sortCharlie, Children: []*Node{}},
			{Name: sortBravo, Children: []*Node{}},
		},
	}

	root.SortChildren()

	// Check root level sorting
	expectedOrder := []string{sortAlpha, sortBravo, sortCharlie, sortZebra}
	for i, expected := range expectedOrder {
		if root.Children[i].Name != expected {
			t.Errorf("SortChildren() root.Children[%d].Name = %v, want %v", i, root.Children[i].Name, expected)
		}
	}

	// Check nested sorting
	nestedOrder := []string{sortAlpha, sortBravo, sortCharlie}
	zebra := root.Children[3] // zebra is now last after sorting
	for i, expected := range nestedOrder {
		if zebra.Children[i].Name != expected {
			t.Errorf("SortChildren() zebra.Children[%d].Name = %v, want %v", i, zebra.Children[i].Name, expected)
		}
	}
}

func TestParsePath(t *testing.T) {
	tests := []struct {
		name string
		path string
		want []string
	}{
		{
			name: "simple path",
			path: "project/target/env",
			want: []string{levelProject, levelTarget, levelEnv},
		},
		{
			name: "with leading slash",
			path: "/project/target",
			want: []string{levelProject, levelTarget},
		},
		{
			name: "with trailing slash",
			path: "project/target/",
			want: []string{levelProject, levelTarget},
		},
		{
			name: "with multiple slashes",
			path: "project//target///env",
			want: []string{levelProject, levelTarget, levelEnv},
		},
		{
			name: "single component",
			path: levelProject,
			want: []string{levelProject},
		},
		{
			name: "empty path",
			path: "",
			want: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parsePath(tt.path)
			if len(got) != len(tt.want) {
				t.Errorf("parsePath() = %v, want %v", got, tt.want)
				return
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("parsePath()[%d] = %v, want %v", i, got[i], tt.want[i])
				}
			}
		})
	}
}
