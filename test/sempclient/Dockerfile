# solace-messaging-go-client
#
# Copyright 2023-2026 Solace Corporation. All rights reserved.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Based on https://github.com/swagger-api/swagger-codegen/blob/3.0.0/modules/swagger-codegen-cli/Dockerfile as general reference
# specifically using https://github.com/swagger-api/swagger-codegen/blob/v3.0.40/modules/swagger-codegen-cli/Dockerfile as reference
# use amazoncorretto:8-alpine-jre as base as multi arch is supported for x86_64 and arm64
FROM amazoncorretto:8-alpine-jre
# pull codegen jar from maven.org with retries so transient 429 responses do not fail the build
ARG SWAGGER_VER=3.0.40
ENV SWAGGER_VERSION=${SWAGGER_VER}
RUN mkdir -p /opt/swagger-codegen-cli && \
    artifact="swagger-codegen-cli-${SWAGGER_VERSION}.jar" && \
    downloaded=0 && \
    for base in https://repo1.maven.org/maven2 https://repo.maven.apache.org/maven2; do \
        for attempt in 1 2 3 4 5; do \
            if wget -q -O /opt/swagger-codegen-cli/swagger-codegen-cli.jar \
                "${base}/io/swagger/codegen/v3/swagger-codegen-cli/${SWAGGER_VERSION}/${artifact}"; then \
                downloaded=1; \
                break; \
            fi; \
            echo "Download failed from ${base} (attempt ${attempt}), retrying..." >&2; \
            sleep $((attempt * 2)); \
        done; \
        if [ "${downloaded}" -eq 1 ]; then \
            break; \
        fi; \
    done && \
    if [ "${downloaded}" -ne 1 ]; then \
        echo "Failed to download ${artifact}" >&2; \
        exit 1; \
    fi
# use entrypoint and cmd from reference dockerfile
ENTRYPOINT ["java", "-jar", "/opt/swagger-codegen-cli/swagger-codegen-cli.jar"]

CMD ["help"]
