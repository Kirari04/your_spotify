import { computed, ref, watch, type Ref } from "vue";

export function useScrollPagination(
  query: {
    hasNextPage: Ref<boolean>;
    isFetching: Ref<boolean>;
    isFetchNextPageError: Ref<boolean>;
    isPlaceholderData: Ref<boolean>;
    fetchNextPage: (options: { cancelRefetch: boolean }) => unknown;
  },
  enabled = () => true,
) {
  const end = ref<HTMLElement>();
  const ready = computed(
    () =>
      enabled() &&
      query.hasNextPage.value &&
      !query.isFetching.value &&
      !query.isFetchNextPageError.value &&
      !query.isPlaceholderData.value,
  );

  watch(
    [end, ready],
    ([target, canLoad], _, cleanup) => {
      if (!target || !canLoad) return;
      const observer = new IntersectionObserver(
        ([entry]) => {
          if (entry?.isIntersecting && ready.value && end.value === target) {
            void query.fetchNextPage({ cancelRefetch: false });
          }
        },
        { rootMargin: "0px 0px 120px" },
      );
      observer.observe(target);
      cleanup(() => observer.disconnect());
    },
    { flush: "post" },
  );
  return end;
}
