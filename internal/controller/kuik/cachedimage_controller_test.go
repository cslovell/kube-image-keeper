package kuik

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kuikv1alpha1 "github.com/enix/kube-image-keeper/api/kuik/v1alpha1"
	"github.com/enix/kube-image-keeper/internal/registry"
)

var _ = Describe("CachedImage Controller", func() {

	const timeout = time.Second * 30
	const interval = time.Second * 1

	Context("When creating CachedImages", func() {
		It("Should expire image that are not retained only", func() {
			fetched := &kuikv1alpha1.CachedImageList{}

			By("Creating an image without the retain flag", func() {
				Expect(k8sClient.Create(context.Background(), &kuikv1alpha1.CachedImage{
					ObjectMeta: metav1.ObjectMeta{
						Name: "nginx",
					},
					Spec: kuikv1alpha1.CachedImageSpec{
						SourceImage: "nginx",
					},
				})).Should(Succeed())

				Eventually(func() []kuikv1alpha1.CachedImage {
					expiringCachedImages := []kuikv1alpha1.CachedImage{}
					_ = k8sClient.List(context.Background(), fetched)
					for _, cachedImage := range fetched.Items {
						if cachedImage.Spec.ExpiresAt != nil {
							expiringCachedImages = append(expiringCachedImages, cachedImage)
						}
					}
					return expiringCachedImages
				}, timeout, interval).Should(HaveLen(1))
			})

			By("Creating an expiring image with the retain flag", func() {
				Expect(k8sClient.Create(context.Background(), &kuikv1alpha1.CachedImage{
					ObjectMeta: metav1.ObjectMeta{
						Name: "alpine",
					},
					Spec: kuikv1alpha1.CachedImageSpec{
						SourceImage: "alpine",
						Retain:      true,
						ExpiresAt:   &metav1.Time{Time: time.Now().Add(time.Hour)},
					},
				})).Should(Succeed())

				Eventually(func() []kuikv1alpha1.CachedImage {
					expiringCachedImages := []kuikv1alpha1.CachedImage{}
					_ = k8sClient.List(context.Background(), fetched)
					for _, cachedImage := range fetched.Items {
						if cachedImage.Spec.ExpiresAt != nil {
							expiringCachedImages = append(expiringCachedImages, cachedImage)
						}
					}
					return expiringCachedImages
				}, timeout, interval).Should(HaveLen(1))
			})

		})
	})
})

var _ = Describe("Fallback Pull Secret Integration", func() {

	Context("Discovery against real API server", func() {
		It("Should return only labeled secrets", func() {
			refs, err := registry.DiscoverFallbackPullSecrets(k8sClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(refs).To(HaveLen(1))
			Expect(refs[0]).To(Equal(types.NamespacedName{
				Namespace: "test-fallback-ns",
				Name:      "test-fallback-pull-secret",
			}))
		})

		It("Should not return unlabeled secrets", func() {
			refs, err := registry.DiscoverFallbackPullSecrets(k8sClient)
			Expect(err).NotTo(HaveOccurred())
			for _, ref := range refs {
				Expect(ref.Name).NotTo(Equal("unlabeled-secret"))
			}
		})
	})

	Context("Caching with fallback secrets present", func() {
		const timeout = time.Second * 30
		const interval = time.Second * 1

		It("Should cache image with fallback secrets present", func() {
			// Use the sanitized name directly so ForceName doesn't need to rename
			sanitizedName := "docker.io-library-busybox-latest"
			Expect(k8sClient.Create(context.Background(), &kuikv1alpha1.CachedImage{
				ObjectMeta: metav1.ObjectMeta{
					Name: sanitizedName,
				},
				Spec: kuikv1alpha1.CachedImageSpec{
					SourceImage: "busybox:latest",
					Retain:      true,
				},
			})).Should(Succeed())

			Eventually(func() bool {
				var ci kuikv1alpha1.CachedImage
				if err := k8sClient.Get(context.Background(), types.NamespacedName{Name: sanitizedName}, &ci); err != nil {
					return false
				}
				return ci.Status.IsCached && ci.Status.Phase == "Ready"
			}, timeout, interval).Should(BeTrue())
		})
	})

	Context("Late-labeled secret discovery", func() {
		const discoveryTimeout = time.Second * 5
		const discoveryInterval = time.Second * 1

		It("Should discover secrets labeled after controller startup", func() {
			// Create a new namespace and labeled secret AFTER the controller has started
			lateNs := &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{Name: "test-late-ns"},
			}
			Expect(k8sClient.Create(context.Background(), lateNs)).Should(Succeed())

			lateSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "late-fallback-secret",
					Namespace: "test-late-ns",
					Labels:    map[string]string{registry.FallbackPullSecretLabel: "true"},
				},
				Type: corev1.SecretTypeDockerConfigJson,
				Data: map[string][]byte{
					corev1.DockerConfigJsonKey: []byte(`{"auths":{"https://late.example.com":{"auth":"dGVzdDp0ZXN0"}}}`),
				},
			}
			Expect(k8sClient.Create(context.Background(), lateSecret)).Should(Succeed())

			// The watch-based refresh should pick up the new labeled secret
			Eventually(func() []types.NamespacedName {
				return reconciler.GetFallbackPullSecrets()
			}, discoveryTimeout, discoveryInterval).Should(ContainElement(types.NamespacedName{
				Namespace: "test-late-ns",
				Name:      "late-fallback-secret",
			}))
		})
	})

	// TODO: Fix - DiscoverFallbackPullSecrets should filter by secret type
	Context("Invalid secret type discovery", func() {
		It("Should not discover Opaque secrets even if labeled", func() {
			opaqueNs := &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{Name: "test-opaque-ns"},
			}
			Expect(k8sClient.Create(context.Background(), opaqueNs)).Should(Succeed())

			opaqueSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "opaque-labeled-secret",
					Namespace: "test-opaque-ns",
					Labels:    map[string]string{registry.FallbackPullSecretLabel: "true"},
				},
				Type: corev1.SecretTypeOpaque,
				Data: map[string][]byte{
					"some-key": []byte("not-docker-config"),
				},
			}
			Expect(k8sClient.Create(context.Background(), opaqueSecret)).Should(Succeed())

			// Re-discover all fallback secrets from the real API server
			refs, err := registry.DiscoverFallbackPullSecrets(k8sClient)
			Expect(err).NotTo(HaveOccurred())

			// This assertion will FAIL: DiscoverFallbackPullSecrets returns any labeled
			// secret regardless of type, but should only return dockerconfigjson secrets
			for _, ref := range refs {
				Expect(ref.Name).NotTo(Equal("opaque-labeled-secret"))
			}
		})
	})

	// BUG: cacheImage() short-circuits when UpToDate is true (digest == upstreamDigest),
	// even if the image is not actually present in the local registry. This can happen
	// when the local registry loses data (e.g., S3 eviction) but the CachedImage status
	// still has the old digest. The reconciler thinks "nothing to do" and never re-pulls.
	// Fix: check IsCached alongside UpToDate before skipping the pull.
	Context("Re-cache when image is missing from local registry but UpToDate", func() {
		const timeout = time.Second * 30
		const interval = time.Second * 1

		It("Should re-cache image even when digest matches upstream if not in local registry", func() {
			sanitizedName := "docker.io-library-alpine-3.18"
			ci := &kuikv1alpha1.CachedImage{
				ObjectMeta: metav1.ObjectMeta{
					Name: sanitizedName,
				},
				Spec: kuikv1alpha1.CachedImageSpec{
					SourceImage: "alpine:3.18",
					Retain:      true,
				},
			}
			Expect(k8sClient.Create(context.Background(), ci)).Should(Succeed())

			// Wait for initial caching to complete
			Eventually(func() bool {
				var fetched kuikv1alpha1.CachedImage
				if err := k8sClient.Get(context.Background(), types.NamespacedName{Name: sanitizedName}, &fetched); err != nil {
					return false
				}
				return fetched.Status.IsCached && fetched.Status.Phase == "Ready"
			}, timeout, interval).Should(BeTrue())

			// Simulate registry data loss: delete the image from the local registry
			// AND clear IsCached (mimics S3 eviction)
			var fetched kuikv1alpha1.CachedImage
			Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: sanitizedName}, &fetched)).Should(Succeed())
			savedDigest := fetched.Status.Digest

			// Delete the image from the local Docker registry to simulate data loss
			err := registry.DeleteImage("alpine:3.18")
			Expect(err).NotTo(HaveOccurred())

			patch := []byte(`{"status":{"isCached":false}}`)
			Expect(k8sClient.Status().Patch(context.Background(), &fetched,
				client.RawPatch(types.MergePatchType, patch))).Should(Succeed())

			// Verify the simulated state: not cached but digest still matches upstream
			Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: sanitizedName}, &fetched)).Should(Succeed())
			Expect(fetched.Status.IsCached).To(BeFalse())
			Expect(fetched.Status.Digest).To(Equal(savedDigest))
			Expect(fetched.Status.UpToDate).To(BeTrue())

			// Trigger reconciliation via forceUpdate annotation
			fetched.Annotations = map[string]string{
				"cachedimage.kuik.enix.io/forceUpdate": "true",
			}
			Expect(k8sClient.Update(context.Background(), &fetched)).Should(Succeed())

			// BUG: The reconciler sees UpToDate=true and returns early in cacheImage()
			// without checking IsCached. The image is never re-pulled.
			// This assertion WILL FAIL until the bug is fixed.
			Eventually(func() bool {
				var ci kuikv1alpha1.CachedImage
				if err := k8sClient.Get(context.Background(), types.NamespacedName{Name: sanitizedName}, &ci); err != nil {
					return false
				}
				return ci.Status.IsCached
			}, timeout, interval).Should(BeTrue(), "Image should be re-cached when missing from local registry, even if UpToDate")
		})
	})

	Context("Secret content rotation", func() {
		It("Should pick up rotated secret credentials on next fetch", func() {
			// Fetch the current fallback secret content
			secrets, err := registry.GetPullSecretsByNamespacedName(k8sClient, fallbackPullSecrets)
			Expect(err).NotTo(HaveOccurred())
			Expect(secrets).To(HaveLen(1))
			originalAuth := secrets[0].Data[corev1.DockerConfigJsonKey]

			// Rotate the secret content in the API server
			rotatedData := []byte(`{"auths":{"https://example.com":{"auth":"cm90YXRlZDpjcmVkcw=="}}}`)
			secret := &corev1.Secret{}
			Expect(k8sClient.Get(context.Background(), fallbackPullSecrets[0], secret)).Should(Succeed())
			secret.Data[corev1.DockerConfigJsonKey] = rotatedData
			Expect(k8sClient.Update(context.Background(), secret)).Should(Succeed())

			// Re-fetch - should see the rotated content because GetPullSecretsByNamespacedName
			// calls apiReader.Get() fresh on every invocation
			secrets, err = registry.GetPullSecretsByNamespacedName(k8sClient, fallbackPullSecrets)
			Expect(err).NotTo(HaveOccurred())
			Expect(secrets).To(HaveLen(1))
			Expect(secrets[0].Data[corev1.DockerConfigJsonKey]).NotTo(Equal(originalAuth))
			Expect(secrets[0].Data[corev1.DockerConfigJsonKey]).To(Equal(rotatedData))

			// Restore original content for subsequent tests
			secret.Data[corev1.DockerConfigJsonKey] = originalAuth
			Expect(k8sClient.Update(context.Background(), secret)).Should(Succeed())
		})
	})

	Context("Deleted fallback secret handling", func() {
		It("Should handle deleted fallback secret gracefully without crashing", func() {
			// Delete the test fallback secret that was created in BeforeSuite
			secret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-fallback-pull-secret",
					Namespace: "test-fallback-ns",
				},
			}
			Expect(k8sClient.Delete(context.Background(), secret)).Should(Succeed())

			// GetPullSecretsByNamespacedName should handle the NotFound gracefully:
			// it skips missing secrets instead of erroring
			secrets, err := registry.GetPullSecretsByNamespacedName(k8sClient, fallbackPullSecrets)
			Expect(err).NotTo(HaveOccurred())
			Expect(secrets).To(BeEmpty())

			// Recreate the secret for subsequent tests
			recreatedSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-fallback-pull-secret",
					Namespace: "test-fallback-ns",
					Labels:    map[string]string{registry.FallbackPullSecretLabel: "true"},
				},
				Type: corev1.SecretTypeDockerConfigJson,
				Data: map[string][]byte{
					corev1.DockerConfigJsonKey: []byte(`{"auths":{"https://example.com":{"auth":"dGVzdDp0ZXN0"}}}`),
				},
			}
			Expect(k8sClient.Create(context.Background(), recreatedSecret)).Should(Succeed())
		})
	})
})
