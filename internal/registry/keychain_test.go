package registry

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"testing"

	ecrLogin "github.com/awslabs/amazon-ecr-credential-helper/ecr-login"
	"github.com/chrismellard/docker-credential-acr-env/pkg/credhelper"
	"github.com/docker/cli/cli/config"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/v1/google"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type mockClient struct {
	client.Client
	produceError bool
	namespace    string
}

var pullSecrets = map[string]corev1.Secret{
	"missing_.dockerconfigjson": {
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{},
	},
	"missing_.dockercfg": {
		Type: corev1.SecretTypeDockercfg,
		Data: map[string][]byte{},
	},
	"invalidSecretType": {
		Type: corev1.SecretTypeBasicAuth,
		Data: map[string][]byte{},
	},
	"invalidJson": {
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: []byte("invalid"),
		},
	},
	"invalidConfigurationFile": {
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: []byte("{\"auths\":{\"https://index.docker.io/v1/\":{\"auth\":\"00000000\"}}}"),
		},
	},
	"foo": {
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: []byte("{\"auths\":{\"https://index.docker.io/v1/\":{\"auth\":\"bG9naW46cGFzc3dvcmQ=\"}}}"),
		},
	},
	"bar": {
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: []byte("{\"auths\":{\"localhost:5000\":{\"auth\":\"bG9jYWxsb2dpbjpsb2NhbHBhc3N3b3Jk\"}}}"),
		},
	},
	"foobar": {
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: []byte("{\"auths\":{\"https://index.docker.io/v1/\":{\"auth\":\"bG9naW46cGFzc3dvcmQ=\"},\"localhost:5000\":{\"auth\":\"bG9jYWxsb2dpbjpsb2NhbHBhc3N3b3Jk\"}}}"),
		},
	},
	"dockercfg": {
		Type: corev1.SecretTypeDockercfg,
		Data: map[string][]byte{
			corev1.DockerConfigKey: []byte("{\"https://index.docker.io/v1/\":{\"username\":\"login\",\"password\":\"password\"}}"),
		},
	},
	"fallback-dockerhub": {
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{FallbackPullSecretLabel: "true"},
		},
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: []byte(`{"auths":{"https://index.docker.io/v1/":{"auth":"bG9naW46cGFzc3dvcmQ="}}}`),
		},
	},
	"fallback-local": {
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{FallbackPullSecretLabel: "true"},
		},
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: []byte(`{"auths":{"localhost:5000":{"auth":"bG9jYWxsb2dpbjpsb2NhbHBhc3N3b3Jk"}}}`),
		},
	},
	"fallback-opaque": {
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{FallbackPullSecretLabel: "true"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"some-key": []byte("not-docker-config"),
		},
	},
}

var clientError = errors.New("an error occurred")
var _, invalidJsonError = config.LoadFromReader(bytes.NewReader([]byte("invalid")))

func (m mockClient) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if m.produceError {
		return clientError
	}
	secretList, ok := list.(*corev1.SecretList)
	if !ok {
		return fmt.Errorf("unexpected list type")
	}

	listOpts := &client.ListOptions{}
	for _, opt := range opts {
		opt.ApplyToList(listOpts)
	}

	for name, secret := range pullSecrets {
		s := corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: m.namespace,
				Labels:    secret.Labels,
			},
			Data: secret.Data,
			Type: secret.Type,
		}
		if listOpts.LabelSelector != nil && !listOpts.LabelSelector.Matches(labels.Set(s.Labels)) {
			continue
		}
		secretList.Items = append(secretList.Items, s)
	}
	return nil
}

func (m mockClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if m.produceError {
		return clientError
	}

	if key.Namespace != m.namespace {
		return apierrors.NewNotFound(schema.GroupResource{}, key.String())
	}

	secret := obj.(*corev1.Secret)
	s, ok := pullSecrets[key.Name]
	if !ok {
		return apierrors.NewNotFound(schema.GroupResource{}, key.String())
	}
	*secret = s

	return nil
}

func TestResolve(t *testing.T) {
	expectedAuthConfig := authn.AuthConfig{
		Username:      "username",
		Password:      "password",
		Auth:          "auth",
		IdentityToken: "identityToken",
		RegistryToken: "registryToken",
	}
	keychain := authConfigKeychain{
		AuthConfig: expectedAuthConfig,
	}

	g := NewWithT(t)
	auth, err := keychain.Resolve(nil)
	g.Expect(err).To(BeNil())

	authConfig, err := auth.Authorization()
	g.Expect(*authConfig).To(Equal(expectedAuthConfig))
	g.Expect(err).To(BeNil())
}

func TestGetKeychains(t *testing.T) {
	defaultKeychains := []authn.Keychain{
		google.Keychain,
		authn.NewKeychainFromHelper(credhelper.NewACRCredentialsHelper()),
	}
	dockerHubKeychains := append(defaultKeychains, &authConfigKeychain{
		AuthConfig: authn.AuthConfig{
			Username: "login",
			Password: "password",
		},
	})
	localKeychains := append(defaultKeychains, &authConfigKeychain{
		AuthConfig: authn.AuthConfig{
			Username: "locallogin",
			Password: "localpassword",
		},
	})

	tests := []struct {
		name              string
		repositoryName    string
		pullSecrets       []corev1.Secret
		expectedKeychains []authn.Keychain
		wantErr           error
	}{
		{
			name:              "Empty",
			expectedKeychains: defaultKeychains,
		},
		{
			name:              "Empty bis",
			pullSecrets:       []corev1.Secret{{}, {}, {}},
			expectedKeychains: defaultKeychains,
		},
		{
			name: "Multiple secrets (dockerhub)",
			pullSecrets: []corev1.Secret{
				pullSecrets["foo"],
				pullSecrets["bar"],
			},
			expectedKeychains: dockerHubKeychains,
		},
		{
			name:           "Multiple secrets (localhost)",
			repositoryName: "localhost:5000/alpine",
			pullSecrets: []corev1.Secret{
				pullSecrets["foo"],
				pullSecrets["bar"],
			},
			expectedKeychains: localKeychains,
		},
		{
			name: "Missing .dockerconfigjson",
			pullSecrets: []corev1.Secret{
				pullSecrets["missing_.dockerconfigjson"],
			},
			expectedKeychains: defaultKeychains,
		},
		{
			name: "Missing .dockercfg",
			pullSecrets: []corev1.Secret{
				pullSecrets["missing_.dockercfg"],
			},
			expectedKeychains: defaultKeychains,
		},
		{
			name: "Invalid secret type",
			pullSecrets: []corev1.Secret{
				pullSecrets["invalidSecretType"],
			},
			expectedKeychains: defaultKeychains,
		},
		{
			name: "Multiple secrets in one .dockerconfigjson (dockerhub)",
			pullSecrets: []corev1.Secret{
				pullSecrets["foobar"],
			},
			expectedKeychains: dockerHubKeychains,
		},
		{
			name:           "Multiple secrets in one .dockerconfigjson (localhost)",
			repositoryName: "localhost:5000/alpine",
			pullSecrets: []corev1.Secret{
				pullSecrets["foobar"],
			},
			expectedKeychains: localKeychains,
		},
		{
			name: ".dockercfg format",
			pullSecrets: []corev1.Secret{
				pullSecrets["dockercfg"],
			},
			expectedKeychains: dockerHubKeychains,
		},
		{
			name: "Invalid json",
			pullSecrets: []corev1.Secret{
				pullSecrets["invalidJson"],
			},
			wantErr: invalidJsonError,
		},
		{
			name: "Invalid configuration file",
			pullSecrets: []corev1.Secret{
				pullSecrets["invalidConfigurationFile"],
			},
			wantErr: errors.New("unable to parse auth field, must be formatted as base64(username:password)"),
		},
		{
			name:           "Invalid image name",
			repositoryName: ":::://::",
			wantErr:        errors.New("couldn't parse image name: invalid reference format"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			if tt.repositoryName == "" {
				tt.repositoryName = "alpine"
			}

			keychains, err := GetKeychains(tt.repositoryName, tt.pullSecrets)

			if tt.wantErr == nil {
				g.Expect(err).To(Succeed())
				g.Expect(keychains).To(ConsistOf(tt.expectedKeychains))
			} else {
				g.Expect(err).To(MatchError(tt.wantErr))
				g.Expect(keychains).To(BeNil())
			}
		})
	}

	t.Run("Not from Amazon ECR", func(t *testing.T) {
		g := NewWithT(t)
		keychains, err := GetKeychains("alpine", []corev1.Secret{})
		g.Expect(err).To(BeNil())
		g.Expect(keychains).ToNot(ContainElement(authn.NewKeychainFromHelper(ecrLogin.NewECRHelper())))
	})

	t.Run("From Amazon ECR", func(t *testing.T) {
		g := NewWithT(t)
		keychains, err := GetKeychains("000000000000.dkr.ecr.eu-west-1.amazonaws.com/some-image", []corev1.Secret{})
		g.Expect(err).To(BeNil())
		g.Expect(keychains).To(ContainElement(authn.NewKeychainFromHelper(ecrLogin.NewECRHelper())))
	})
}

func TestGetPullSecrets(t *testing.T) {
	tests := []struct {
		name               string
		pullSecrets        []string
		clientProduceError bool
		wantErr            error
	}{
		{
			name: "Empty",
		},
		{
			name: "Existing secrets",
			pullSecrets: []string{
				"foo",
				"bar",
			},
		},
		{
			name: "Missing secret",
			pullSecrets: []string{
				"missing",
			},
		},
		{
			name: "Some missing, some existing secrets",
			pullSecrets: []string{
				"foo",
				"missing",
				"bar",
				"not_existing",
			},
		},
		{
			name: "Client returns an error",
			pullSecrets: []string{
				"foo",
			},
			clientProduceError: true,
			wantErr:            clientError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			namespace := make([]byte, 10)
			_, err := rand.Read(namespace)
			g.Expect(err).To(BeNil())

			apiReader := mockClient{produceError: tt.clientProduceError, namespace: string(namespace)}
			secrets, err := GetPullSecrets(apiReader, string(namespace), tt.pullSecrets)

			expectedSecrets := []corev1.Secret{}
			for _, pullSecretName := range tt.pullSecrets {
				if secret, ok := pullSecrets[pullSecretName]; ok {
					expectedSecrets = append(expectedSecrets, secret)
				}
			}

			if tt.wantErr == nil {
				g.Expect(err).To(Succeed())
				g.Expect(secrets).To(ConsistOf(expectedSecrets))
			} else {
				g.Expect(err).To(MatchError(tt.wantErr))
				g.Expect(secrets).To(BeNil())
			}
		})
	}
}

func TestGetPullSecretsByNamespacedName(t *testing.T) {
	tests := []struct {
		name               string
		refs               []types.NamespacedName
		clientProduceError bool
		wantErr            error
	}{
		{
			name: "Empty refs",
			refs: []types.NamespacedName{},
		},
		{
			name: "Existing secrets",
			refs: []types.NamespacedName{
				{Name: "foo"},
				{Name: "bar"},
			},
		},
		{
			name: "Missing secret (NotFound)",
			refs: []types.NamespacedName{
				{Name: "missing"},
			},
		},
		{
			name: "Some missing, some existing",
			refs: []types.NamespacedName{
				{Name: "foo"},
				{Name: "missing"},
				{Name: "bar"},
			},
		},
		{
			name: "Client error",
			refs: []types.NamespacedName{
				{Name: "foo"},
			},
			clientProduceError: true,
			wantErr:            clientError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			namespace := make([]byte, 10)
			_, err := rand.Read(namespace)
			g.Expect(err).To(BeNil())

			// Set the namespace on each ref to match the mock client's expected namespace
			ns := string(namespace)
			refs := make([]types.NamespacedName, len(tt.refs))
			for i, ref := range tt.refs {
				refs[i] = types.NamespacedName{Namespace: ns, Name: ref.Name}
			}

			apiReader := mockClient{produceError: tt.clientProduceError, namespace: ns}
			secrets, err := GetPullSecretsByNamespacedName(apiReader, refs)

			expectedSecrets := []corev1.Secret{}
			for _, ref := range tt.refs {
				if secret, ok := pullSecrets[ref.Name]; ok {
					expectedSecrets = append(expectedSecrets, secret)
				}
			}

			if tt.wantErr == nil {
				g.Expect(err).To(Succeed())
				g.Expect(secrets).To(ConsistOf(expectedSecrets))
			} else {
				g.Expect(err).To(MatchError(tt.wantErr))
				g.Expect(secrets).To(BeNil())
			}
		})
	}

	t.Run("Content rotation is picked up on re-fetch", func(t *testing.T) {
		g := NewWithT(t)
		ns := "rotation-test-ns"
		refs := []types.NamespacedName{{Namespace: ns, Name: "foo"}}
		apiReader := mockClient{namespace: ns}

		// First fetch - original content
		secrets, err := GetPullSecretsByNamespacedName(apiReader, refs)
		g.Expect(err).To(Succeed())
		g.Expect(secrets).To(HaveLen(1))
		originalData := secrets[0].Data[corev1.DockerConfigJsonKey]

		// Simulate credential rotation by updating the secret data
		original := pullSecrets["foo"]
		rotated := original.DeepCopy()
		rotated.Data = map[string][]byte{
			corev1.DockerConfigJsonKey: []byte(`{"auths":{"https://index.docker.io/v1/":{"auth":"cm90YXRlZDpjcmVkcw=="}}}`),
		}
		pullSecrets["foo"] = *rotated
		defer func() { pullSecrets["foo"] = original }()

		// Second fetch - should see rotated content
		secrets, err = GetPullSecretsByNamespacedName(apiReader, refs)
		g.Expect(err).To(Succeed())
		g.Expect(secrets).To(HaveLen(1))
		g.Expect(secrets[0].Data[corev1.DockerConfigJsonKey]).NotTo(Equal(originalData))
		g.Expect(secrets[0].Data[corev1.DockerConfigJsonKey]).To(Equal(rotated.Data[corev1.DockerConfigJsonKey]))
	})
}

func TestDiscoverFallbackPullSecrets(t *testing.T) {
	// TODO: Fix - currently returns 3 (includes Opaque) because there's no type filtering
	t.Run("Only labeled secrets returned", func(t *testing.T) {
		g := NewWithT(t)
		apiReader := mockClient{namespace: "default"}
		refs, err := DiscoverFallbackPullSecrets(apiReader)

		g.Expect(err).To(Succeed())
		g.Expect(refs).To(HaveLen(2))
		names := map[string]bool{}
		for _, ref := range refs {
			g.Expect(ref.Namespace).To(Equal("default"))
			names[ref.Name] = true
		}
		g.Expect(names).To(HaveKey("fallback-dockerhub"))
		g.Expect(names).To(HaveKey("fallback-local"))
	})

	t.Run("Unlabeled secrets excluded", func(t *testing.T) {
		g := NewWithT(t)
		apiReader := mockClient{namespace: "default"}
		refs, err := DiscoverFallbackPullSecrets(apiReader)

		g.Expect(err).To(Succeed())
		names := map[string]bool{}
		for _, ref := range refs {
			names[ref.Name] = true
		}
		unlabeledNames := []string{"foo", "bar", "foobar", "dockercfg", "invalidJson", "invalidConfigurationFile", "invalidSecretType", "missing_.dockerconfigjson", "missing_.dockercfg"}
		for _, name := range unlabeledNames {
			g.Expect(names).NotTo(HaveKey(name))
		}
	})

	t.Run("Client error", func(t *testing.T) {
		g := NewWithT(t)
		apiReader := mockClient{produceError: true, namespace: "default"}
		_, err := DiscoverFallbackPullSecrets(apiReader)

		g.Expect(err).To(HaveOccurred())
	})

	// TODO: Fix - DiscoverFallbackPullSecrets should filter by secret type
	t.Run("Opaque labeled secret should be excluded", func(t *testing.T) {
		g := NewWithT(t)
		apiReader := mockClient{namespace: "default"}
		refs, err := DiscoverFallbackPullSecrets(apiReader)

		g.Expect(err).To(Succeed())
		names := map[string]bool{}
		for _, ref := range refs {
			names[ref.Name] = true
		}
		// This will FAIL: DiscoverFallbackPullSecrets returns any labeled secret
		// regardless of type, but should only return kubernetes.io/dockerconfigjson secrets
		g.Expect(names).NotTo(HaveKey("fallback-opaque"))
	})
}
