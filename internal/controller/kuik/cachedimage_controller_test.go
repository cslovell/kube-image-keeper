package kuik

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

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
})
